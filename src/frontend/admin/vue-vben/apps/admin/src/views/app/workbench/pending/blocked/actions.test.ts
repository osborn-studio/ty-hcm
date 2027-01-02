// 处置动作看本次业务授权和重新核对结果。
import type { Ticket } from '../../../personnel/approval/desk';

import { expect, it } from 'vitest';

import {
  allowed,
  consequence,
  disposition,
  instructions,
  reasonFor,
} from './actions';
import { reviewHint } from './reviews';

// 无重派动作不等于系统会自动分配同名或工资卡任务。
it('只有原工号和启用名单遇到合格人时自动进入原队列', () => {
  for (const kind of ['NAME', 'CARD', 'OLD_STAFF', 'OPENING']) {
    expect(reviewHint({ kind }, 'none')).toBe('paused');
    const automatic = kind === 'OLD_STAFF' || kind === 'OPENING';
    expect(reviewHint({ kind }, 'some')).toBe(
      automatic ? 'automatic' : undefined,
    );
  }
});

// 虚构原单不包含任何个人证件。
const row: Ticket = {
  kind: 'ENTRY', // 入职
  state: 'BLOCKED', // 审批无人
  actions: ['REASSIGN', 'EXCEPTION_RETURN'], // 验证重查结果的互斥关系
};
const execution: Ticket = {
  kind: 'ENTRY', // 入职执行
  state: 'APPROVED', // 已批
  execution: 'BLOCKED', // 已确认受阻
  actions: ['RESTORE', 'TERMINATE'], // 原批准可用的操作
};

// 原步骤能审批的单据不能混入换人流程。
it('原待办仍能办或尚未查完，不显示换审批人', () => {
  expect(allowed({ ...row, actions: ['APPROVE', 'RETURN'] }, 'some')).toEqual(
    [],
  );
  expect(allowed({ ...row, pending: true }, 'some')).toEqual([]);
  expect(allowed(row)).toEqual([]);
  expect(allowed(row, 'some')).toEqual(['REASSIGN']);
  expect(allowed(row, 'none')).toEqual(['EXCEPTION_RETURN']);
  expect(allowed({ ...row, state: 'PENDING', actions: ['SUSPEND'] })).toEqual([
    'SUSPEND',
  ]);
});

// 已经要求回查的命令没有任何重新办理入口。
it('正在核对结果和终止待核都只能查询', () => {
  expect(allowed({ ...execution, execution: 'CHECKING' })).toEqual([]);
  expect(
    allowed({ ...execution, actions: ['RESTORE', 'CHECK', 'TERMINATE'] }),
  ).toEqual([]);
  expect(disposition({ ...execution, execution: 'CHECKING' })).toBe('checking');
});

// 回避人员由后端按自然人剔除，前端不能用身份补动作。
it.each(['经办人', '当事人', '本次提出人'])('%s 被回避后没有处置动作', () => {
  expect(allowed({ ...execution, actions: [] })).toEqual([]);
  expect(
    allowed({ ...row, actions: ['WITHDRAW'], mine: true }, 'some'),
  ).toEqual([]);
});

// 原离职不能以终止替代正常取消。
it('原离职只按授权恢复，其余事项回离职原单办', () => {
  const exit = { ...execution, kind: 'EXIT', issue: 'PER_INITIATOR' };
  expect(allowed(exit)).toEqual(['RESTORE']);
  expect(disposition(exit)).toBe('exitOwner');
  expect(instructions(exit)).toBe('exitOptions');
  expect(allowed({ ...exit, kind: 'EXIT_DATE' })).toContain('TERMINATE');
});

// 待核、明确用尽和日期锁定必须分开。
it('不能把工号待核当作已用尽，也不混淆实到日和异动锁定', () => {
  expect(disposition({ ...execution, issue: 'PER_NUMBER_EXHAUSTED' })).toBe(
    'exhausted',
  );
  // 没有细分事由就没有锁期依据，只说改期涉及的期间被锁。
  expect(disposition({ ...execution, issue: 'PER_PERIOD_LOCK' })).toBe(
    'changeLock',
  );
  expect(
    disposition({ ...execution, issue: 'PER_PERIOD_LOCK', kind: 'MOVE' }),
  ).toBe('moveLock');
  expect(disposition({ ...execution, kind: 'ENTRY_DATE' })).toBe('dateChange');
});

// 每次终止既要说明事实也要说明核实依据。
it.each(['EXCEPTION_RETURN', 'TERMINATE'])(
  '%s 拒绝改主意、缺原因、缺依据',
  (action) => {
    expect(reasonFor(action, ' 不 想 办 了。 ', '确认记录')).toBeUndefined();
    expect(reasonFor(action, ' 不办了 ', '确认记录')).toBeUndefined();
    expect(reasonFor(action, ' ', '确认记录')).toBeUndefined();
    expect(reasonFor(action, '岗位撤销', ' ')).toBeUndefined();
    expect(reasonFor(action, ' 岗位撤销 ', ' 核准记录 ')).toBe(
      '岗位撤销｜核准记录',
    );
  },
);

// 审批原因只接受单行可打印文字，两个输入框的内容都必须保留。
it('独立终止的多行原因和依据按可打印文本送审', () => {
  expect(reasonFor('TERMINATE', '实到日\r\n已锁定', '核实\t有效')).toBe(
    '实到日 已锁定｜核实 有效',
  );
  expect(reasonFor('TERMINATE', '无法办理', '记录\u0001')).toBeUndefined();
});

// 换人原因和终止依据的要求不同。
it('换人只写原因，不附带其他输入', () => {
  expect(reasonFor('REASSIGN', '  ')).toBeUndefined();
  expect(reasonFor('REASSIGN', ' 主管离职 ', '旧内容')).toBe('主管离职');
});

// 退回审批与异常关单有不同结果和后续路径。
it.each([
  ['ENTRY', 'entryReturned', 'entryEnded'],
  ['MOVE', 'draft', 'moveEnded'],
  ['EXIT', 'draft', 'exitOptions'],
  ['ENTRY_DATE', 'entryOriginal', 'entryOriginal'],
  ['EXIT_DATE', 'exitOriginal', 'exitOriginal'],
  ['EXIT_CANCEL', 'exitOriginal', 'exitOriginal'],
  ['EXIT_REPLACE', 'replacement', 'replacement'],
  ['EXIT_CORRECT', 'correction', 'correction'],
  ['RESTORE_EXIT', 'restoration', 'restoration'],
  ['RESOLUTION', 'ownership', 'ownership'],
])('按 %s 分开写明原单结果和下一步', (kind, returned, ended) => {
  expect(consequence({ ...row, kind }, 'EXCEPTION_RETURN')).toBe(returned);
  expect(consequence({ ...execution, kind }, 'TERMINATE')).toBe(ended);
});

// 原单到岗日被锁和改期已经落实后入职失败均按整单处理。
it('实到日被锁终止保留出勤，已生效的改期按整张入职单说明', () => {
  expect(
    consequence({ ...execution, issue: 'PER_PERIOD_LOCK' }, 'TERMINATE'),
  ).toBe('arrivalEnded');
  expect(
    consequence(
      { ...execution, kind: 'ENTRY_DATE', documentKind: 'ENTRY' },
      'TERMINATE',
    ),
  ).toBe('entryEnded');
});

// 后端明确返回细分状态时不从普通执行状态推断。
it.each([
  ['RESULT_PENDING', 'checking'],
  ['NUMBER_PENDING', 'numberPending'],
  ['NUMBER_EXHAUSTED', 'exhausted'],
  ['MOVE_LOCK', 'moveLock'],
  ['ARRIVAL_LOCK', 'arrivalLock'],
  ['CHANGE_LOCK', 'changeLock'],
  ['EXIT_OWNER_LOST', 'exitOwner'],
  ['IDENTITY_LOST', 'identityLost'],
  ['BASIS_INVALID', 'basisInvalid'],
  ['NAME_RECHECK', 'nameCheck'],
  ['NAME_PHOTO_MISSING', 'missingPhoto'],
])('按工作台事由 %s 指引处理', (blockedKind, expected) => {
  expect(disposition({ ...execution, blockedKind })).toBe(expected);
});

// 改动是否已落实由服务端按最新修订标明。
it('更正、替代和改期按处置对象解释结果', () => {
  const exit = { ...execution, kind: 'EXIT' };
  expect(
    consequence({ ...exit, documentKind: 'CORRECT_EXIT' }, 'TERMINATE'),
  ).toBe('correction');
  expect(
    consequence({ ...exit, documentKind: 'REPLACE_EXIT' }, 'EXCEPTION_RETURN'),
  ).toBe('replacement');
  expect(allowed({ ...exit, documentKind: 'RESCHEDULE_EXIT' })).toContain(
    'TERMINATE',
  );
  expect(allowed({ ...execution, blockedKind: 'RESULT_PENDING' })).toEqual([]);
});

// 没有证明实际到岗的记录，步骤条不能显示已经完成查验。
it('核对结果时不假定到岗，已确认到岗后才显示完成入职受阻', async () => {
  const { stepsFor } = await import('./actions');
  expect(
    stepsFor({ ...execution, blockedKind: 'RESULT_PENDING' }, false).current,
  ).toBe(2);
  expect(stepsFor(execution, true).current).toBe(3);
  expect(stepsFor(row, false).current).toBe(1);
});

// 锁定未解除时明确写出终止的是原单。
it.each(['ARRIVAL_LOCK', 'CHANGE_LOCK'])(
  '%s 受阻单据区分恢复查验、终止原入职和普通继续办理',
  async (blockedKind) => {
    const { actionLabel, stepsFor } = await import('./actions');
    const locked = { ...execution, blockedKind };
    expect(actionLabel(locked, 'TERMINATE')).toBe('endArrival');
    expect(actionLabel(locked, 'RESTORE')).toBe('restoreCheck');
    expect(actionLabel(execution, 'RESTORE')).toBe('RESTORE');
    // 已报到也仍停在到岗这一步，终止的是原入职单。
    expect(stepsFor(locked, true).current).toBe(2);
    expect(consequence(locked, 'TERMINATE')).toBe('arrivalEnded');
  },
);

// 实际到岗日被锁和只锁中间某一天，页面说法不能混用。
it('两种锁定的中文和英文说明各自写明锁的是哪一天', async () => {
  const zh = await import('#/locales/langs/zh-CN/personnelBlocked.json');
  const en = await import('#/locales/langs/en-US/personnelBlocked.json');
  expect(zh.state.arrivalLock).toBe('实际到岗日被锁');
  expect(zh.state.changeLock).toBe('改期涉及的期间被锁');
  expect(en.state.arrivalLock).not.toBe(en.state.changeLock);
  for (const text of [zh, en])
    expect(text.guide.changeLock).toBe(text.guide.arrivalLock);
});
