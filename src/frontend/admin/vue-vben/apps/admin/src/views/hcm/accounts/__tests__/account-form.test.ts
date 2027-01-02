// 只验证界面可执行的操作和字段约束，最终结果由服务器裁定。
import { randomInt } from 'node:crypto';

import { describe, expect, it } from 'vitest';

import {
  type AccountAction,
  type AccountFields,
  availableActions,
  checkForm,
  cleanFields,
  directActions,
} from '../account-form';

/** ASCII 字母与数字，每个字符占 1 个 UTF-8 字节。 */
const ASCII = 'abcdefghijklmnopqrstuvwxyz0123456789';

/** 拉丁扩展字母，每个字符占 2 个 UTF-8 字节。 */
const TWO_BYTE = 'äöüßéè';

/** 常用汉字，每个字符占 3 个 UTF-8 字节。 */
const CJK = '天地玄黄宇宙洪荒';

/** 增补平面字符，每个占 4 个 UTF-8 字节，在 UTF-16 中是代理对。 */
const ASTRAL = '𠮷𠀋𡈽';

/** 按字符（而非 UTF-16 编码单元）从字符池随机合成文本，测试不写死任何口令。 */
function randomText(pool: string, count: number): string {
  // 增补平面字符占两个编码单元，必须先按字符拆分再取样，否则会切出孤代理。
  const chars = [...pool];
  return Array.from(
    { length: count },
    () => chars[randomInt(0, chars.length)],
  ).join('');
}

describe('账号操作', () => {
  // 无管理权限时任何状态都不给入口。
  it('无管理权限拒绝全部操作', () => {
    expect(availableActions('NORMAL', false, false)).toEqual([]);
    expect(availableActions('NORMAL', true, false)).toEqual([]);
    expect(availableActions('DISABLED', true, false)).toEqual([]);
  });

  // 未知或缺失状态一律拒绝，状态值区分大小写。
  it('未知状态拒绝全部操作', () => {
    expect(availableActions(undefined, false, true)).toEqual([]);
    expect(availableActions('', false, true)).toEqual([]);
    expect(availableActions('LOCKED', true, true)).toEqual([]);
    expect(availableActions('normal', false, true)).toEqual([]);
  });

  // 正常账号未绑定人员时可以关联或停用。
  it('正常账号未绑定可关联、停用', () => {
    expect(availableActions('NORMAL', false, true)).toEqual([
      'BIND',
      'DISABLE',
    ]);
  });

  // 正常账号已绑定人员时可以换绑、解绑或停用，不再提供首次关联。
  it('正常账号已绑定可换绑、解绑、停用', () => {
    expect(availableActions('NORMAL', true, true)).toEqual([
      'REBIND',
      'UNBIND',
      'DISABLE',
    ]);
  });

  // 停用账号只能重新启用，是否绑定人员不改变可办动作。
  it('停用账号仅可重新启用', () => {
    expect(availableActions('DISABLED', false, true)).toEqual(['ENABLE']);
    expect(availableActions('DISABLED', true, true)).toEqual(['ENABLE']);
  });
});

describe('字段清洗', () => {
  const empty = {
    password: '',
    personKey: '',
    realname: '',
    reason: '',
    username: '',
  };

  // 每次重新随机合成口令，其余为明显合成的账号资料，并带上首尾空白。
  function filled() {
    return {
      password: `  ${randomText(ASCII, 12)}  `,
      personKey: ' p-1001 ',
      realname: ' 张三 ',
      reason: ' 入职开通 ',
      username: ' zhangsan ',
    };
  }

  // 新建需要登录信息和原因，人员键不属于新建。
  it('新建保留用户名、姓名、口令和原因，清除人员键', () => {
    const raw = filled();
    expect(cleanFields('CREATE', raw)).toEqual({
      password: raw.password,
      personKey: '',
      realname: '张三',
      reason: '入职开通',
      username: 'zhangsan',
    });
  });

  // 口令不 trim：带首尾空白的口令必须原样保留。
  it('口令保留首尾空白', () => {
    const raw = filled();
    expect(raw.password.trim()).not.toBe(raw.password);
    expect(cleanFields('CREATE', raw).password).toBe(raw.password);
  });

  // 停用、启用、解绑只提交原因。
  it('停用、启用、解绑只保留原因', () => {
    for (const action of ['DISABLE', 'ENABLE', 'UNBIND'] as const) {
      expect(cleanFields(action, filled()), action).toEqual({
        ...empty,
        reason: '入职开通',
      });
    }
  });

  // 关联和换绑需要人员键和原因，不携带登录信息。
  it('关联、换绑保留人员键和原因', () => {
    for (const action of ['BIND', 'REBIND'] as const) {
      expect(cleanFields(action, filled()), action).toEqual({
        ...empty,
        personKey: 'p-1001',
        reason: '入职开通',
      });
    }
  });

  // 未填写的字段补为空串。
  it('未填写的字段补为空串', () => {
    expect(cleanFields('CREATE', {})).toEqual(empty);
  });

  // 非法动作不拾取任何字段，口令也不保留。
  it('非法动作清空全部字段', () => {
    expect(cleanFields('RESET_PASSWORD' as AccountAction, filled())).toEqual(
      empty,
    );
    expect(cleanFields('toString' as AccountAction, filled())).toEqual(empty);
  });
});

describe('表单校验', () => {
  const ALL_ACTIONS: readonly AccountAction[] = [
    'BIND',
    'CREATE',
    'DISABLE',
    'ENABLE',
    'REBIND',
    'UNBIND',
  ];

  // 经清洗得到当前动作下全部字段均合法的表单，口令每次随机合成。
  function validFor(action: AccountAction) {
    return cleanFields(action, {
      password: randomText(ASCII, 16),
      personKey: 'p-new',
      realname: '张三',
      reason: '调整分工',
      username: 'zhangsan',
    });
  }

  // 只有换绑需要提供当前绑定人员用于比对。
  function currentFor(action: AccountAction) {
    return action === 'REBIND' ? 'p-old' : undefined;
  }

  // 六种动作全部要求填写原因，按 Unicode 字符计 1-500。
  it('所有动作原因必填且不超过 500 个字符', () => {
    for (const action of ALL_ACTIONS) {
      expect(
        checkForm(action, validFor(action), currentFor(action)),
        action,
      ).toBeUndefined();
      expect(
        checkForm(
          action,
          { ...validFor(action), reason: '\u3000' },
          currentFor(action),
        ),
        action,
      ).toBe('reason');
      expect(
        checkForm(
          action,
          { ...validFor(action), reason: '因'.repeat(500) },
          currentFor(action),
        ),
        action,
      ).toBeUndefined();
      expect(
        checkForm(
          action,
          { ...validFor(action), reason: '因'.repeat(501) },
          currentFor(action),
        ),
        action,
      ).toBe('reason');
    }
  });

  // 非法动作即使字段齐全也不放行，原型链上的同名属性同样视为非法。
  it('非法动作拒绝', () => {
    for (const action of ['RESET_PASSWORD', 'toString', ''] as const) {
      expect(
        checkForm(action as AccountAction, validFor('CREATE')),
        action,
      ).toBe('reason');
    }
  });

  // 以合法的新建表单为底，替换若干字段后校验。
  function checkCreate(patch: Partial<AccountFields>) {
    return checkForm('CREATE', { ...validFor('CREATE'), ...patch });
  }

  // 用户名必填，按 UTF-8 字节限长 1-128。
  it('用户名 1-128 个 UTF-8 字节', () => {
    expect(checkCreate({ username: '' })).toBe('username');
    expect(checkCreate({ username: randomText(ASCII, 1) })).toBeUndefined();
    expect(checkCreate({ username: randomText(ASCII, 128) })).toBeUndefined();
    expect(checkCreate({ username: randomText(ASCII, 129) })).toBe('username');
  });

  // 64 个两字节字符恰好 128 字节；65 个共 130 字节，字符数不足 128 仍超限。
  it('用户名按字节而非字符计数', () => {
    expect(checkCreate({ username: randomText(TWO_BYTE, 64) })).toBeUndefined();
    expect(checkCreate({ username: randomText(TWO_BYTE, 65) })).toBe(
      'username',
    );
  });

  // 用户名是登录标识，首尾空白直接拒绝，不静默去除。
  it('用户名不能有首尾空白', () => {
    const username = randomText(ASCII, 8);
    expect(checkCreate({ username })).toBeUndefined();
    expect(checkCreate({ username: ` ${username}` })).toBe('username');
    expect(checkCreate({ username: `${username}\u3000` })).toBe('username');
  });

  // 姓名必填，按 Unicode 字符计 1-64，代理对算一个字符。
  it('姓名 1-64 个 Unicode 字符', () => {
    expect(checkCreate({ realname: '' })).toBe('realname');
    expect(checkCreate({ realname: randomText(ASTRAL, 64) })).toBeUndefined();
    expect(checkCreate({ realname: randomText(ASTRAL, 65) })).toBe('realname');
  });

  // 口令按 UTF-8 字节限长 12-72。
  it('口令 12-72 个 UTF-8 字节', () => {
    expect(checkCreate({ password: randomText(ASCII, 11) })).toBe('password');
    expect(checkCreate({ password: randomText(ASCII, 12) })).toBeUndefined();
    expect(checkCreate({ password: randomText(ASCII, 72) })).toBeUndefined();
    expect(checkCreate({ password: randomText(ASCII, 73) })).toBe('password');
  });

  // 4 个三字节字符恰好 12 字节，24 个恰好 72 字节；18 个四字节字符恰好 72 字节。
  it('口令按字节而非字符计数', () => {
    expect(checkCreate({ password: randomText(CJK, 3) })).toBe('password');
    expect(checkCreate({ password: randomText(CJK, 4) })).toBeUndefined();
    expect(checkCreate({ password: randomText(CJK, 24) })).toBeUndefined();
    expect(checkCreate({ password: randomText(CJK, 25) })).toBe('password');
    expect(checkCreate({ password: randomText(ASTRAL, 18) })).toBeUndefined();
    expect(checkCreate({ password: randomText(ASTRAL, 19) })).toBe('password');
  });

  // 空口令和纯空白口令都按未设置处理，即使字节数已达到下限。
  it('口令非纯空白', () => {
    expect(checkCreate({ password: '' })).toBe('password');
    expect(checkCreate({ password: ' \t\u3000\u00A0'.repeat(4) })).toBe(
      'password',
    );
  });

  // 口令不 trim：首尾空白原样计入字节数。
  it('口令不去除首尾空白', () => {
    // 15 字节且含非空白字符；若去除空白只剩 11 字节，必须按原样放行。
    expect(
      checkCreate({ password: `  ${randomText(ASCII, 11)}  ` }),
    ).toBeUndefined();
    // 73 字节；若去除空白只剩 70 字节，必须按原样拒绝。
    expect(checkCreate({ password: `${randomText(ASCII, 70)}   ` })).toBe(
      'password',
    );
  });

  // 多个字段同时无效时返回声明顺序中的第一个。
  it('新建返回首个无效字段', () => {
    const blank = cleanFields('CREATE', {});
    expect(checkForm('CREATE', blank)).toBe('username');
    expect(checkForm('CREATE', { ...blank, username: 'zhangsan' })).toBe(
      'realname',
    );
    expect(
      checkForm('CREATE', { ...blank, realname: '张三', username: 'zhangsan' }),
    ).toBe('password');
    expect(
      checkForm('CREATE', {
        ...blank,
        password: randomText(ASCII, 12),
        realname: '张三',
        username: 'zhangsan',
      }),
    ).toBe('reason');
  });

  describe('关联与换绑', () => {
    // 以合法的关联或换绑表单为底，替换若干字段后校验，默认当前人员为 p-old。
    function checkBind(
      action: 'BIND' | 'REBIND',
      patch: Partial<AccountFields>,
      currentPerson = 'p-old',
    ) {
      return checkForm(
        action,
        { ...validFor(action), ...patch },
        currentPerson,
      );
    }

    // 关联和换绑都必须选择稳定人员键，按 Unicode 字符计 1-64。
    it('关联和换绑需要 1-64 字符的人员键', () => {
      for (const action of ['BIND', 'REBIND'] as const) {
        expect(checkBind(action, { personKey: '' }), action).toBe('personKey');
        expect(checkBind(action, { personKey: '\u3000' }), action).toBe(
          'personKey',
        );
        expect(
          checkBind(action, { personKey: randomText(ASTRAL, 64) }),
          action,
        ).toBeUndefined();
        expect(
          checkBind(action, { personKey: randomText(ASTRAL, 65) }),
          action,
        ).toBe('personKey');
      }
    });

    // 换绑必须指向另一个人，不能选择当前绑定的原人员。
    it('换绑不能选择原人员', () => {
      expect(checkBind('REBIND', { personKey: 'p-old' })).toBe('personKey');
      // 比对在去除首尾空白之后进行。
      expect(checkBind('REBIND', { personKey: ' p-old ' })).toBe('personKey');
      expect(checkBind('REBIND', { personKey: 'p-new' })).toBeUndefined();
    });

    // 关联用于尚未绑定的账号，不与任何当前人员比对。
    it('关联不比对当前人员', () => {
      expect(checkBind('BIND', { personKey: 'p-old' })).toBeUndefined();
      expect(checkBind('BIND', { personKey: 'p-new' }, '')).toBeUndefined();
    });

    // 换绑时拿不到当前绑定人员，就无法证明不是原人，按拒绝处理。
    it('换绑缺少当前人员时拒绝', () => {
      expect(checkForm('REBIND', validFor('REBIND'))).toBe('personKey');
      expect(checkBind('REBIND', { personKey: 'p-new' }, '')).toBe('personKey');
    });

    // 人员键先于原因校验。
    it('关联和换绑返回首个无效字段', () => {
      expect(checkForm('BIND', cleanFields('BIND', {}))).toBe('personKey');
      expect(
        checkForm('BIND', { ...cleanFields('BIND', {}), personKey: 'p-new' }),
      ).toBe('reason');
      expect(checkForm('REBIND', cleanFields('REBIND', {}), 'p-old')).toBe(
        'personKey',
      );
    });
  });
});

// 选账版里首次对应和换人要另一位系统管理员核对，旧入口预览时就会被拒绝。
describe('选账版的旧入口', () => {
  it('不再提供关联和换绑，其余动作和原版不变', () => {
    const books = ['hcm:books:enabled'];
    const bound = availableActions('NORMAL', true, true);
    const free = availableActions('NORMAL', false, true);
    expect(directActions(bound, books)).toEqual(['UNBIND', 'DISABLE']);
    expect(directActions(free, books)).toEqual(['DISABLE']);
    expect(directActions(bound, [])).toEqual(bound);
    expect(directActions(free, [])).toEqual(free);
  });
});
