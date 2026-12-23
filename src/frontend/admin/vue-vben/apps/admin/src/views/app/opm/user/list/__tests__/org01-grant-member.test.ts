// 两个成员入口共用账套时间，并把结构化预览与原读取稳定关联。
import type { HcmAllocationView } from '#/api';
import type {
  UserEdit,
  UserEditImpact,
} from '#/api/composables/enterprise-users';

import { expect, it } from 'vitest';

import { editorIssue, initialIntent, validReview } from '../editor';
import { scopeDraft, scopeFields, scopeProblem } from '../user-scope';

const view: HcmAllocationView = {
  assigned: true,
  context: { bookId: '1', timeZone: 'Asia/Shanghai', evaluatedAt: '' },
  from: '2098-12-31T10:00:00Z',
  guardVersion: '42',
  items: [
    {
      id: 'view',
      dateFrom: '',
      dateTo: '',
      name: '排班查看',
      until: '2099-01-01T10:00:00.123456789Z',
      limit: ['a'],
      selected: ['a'],
      usable: true,
      objects: [
        { id: 'a', name: '门店（12）', group: '', key: 'a', kind: 'STORE' },
      ],
    },
  ],
  roleId: 5,
  roleName: '排班核对员',
  sourceVersion: 'v1',
  until: '2098-12-31T10:00:00.123456789Z',
  userId: 3,
};

it('初始化、输入和提交使用同一账套时区并保留上限原始精度', () => {
  const draft = scopeDraft(view, 'ASSIGN');
  expect(draft.from).toBe('2098-12-31T18:00:00');
  expect(draft.until).toBe('2098-12-31T18:00:00');
  expect(scopeFields(draft).until).toBe('2098-12-31T10:00:00.123456789Z');
  expect(scopeFields(draft).from).toBe('2098-12-31T10:00:00Z');
  draft.until = '2099-01-01T18:00:00';
  expect(scopeFields(draft).until).toBe('2099-01-01T10:00:00.123456789Z');
  expect(scopeProblem(draft, '42')).toBeUndefined();
});

it('缺失、非法和冲突时区阻止依赖时间的成员申请', () => {
  for (const context of [
    undefined,
    { bookId: '1', timeZone: '', evaluatedAt: '' },
    { bookId: '1', timeZone: 'Mars/Base', evaluatedAt: '' },
  ]) {
    const draft = scopeDraft({ ...view, context }, 'ASSIGN');
    expect(scopeProblem(draft, '42')).toBe('timeZone');
  }
  const conflict = scopeDraft(
    {
      ...view,
      context: { bookId: '2', timeZone: 'Asia/Shanghai', evaluatedAt: '' },
    },
    'ASSIGN',
  );
  const intent = {
    ...initialIntent(),
    reason: '调整',
    allocations: [conflict],
  };
  expect(
    editorIssue({ context: view.context, guardVersion: '42' }, intent),
  ).toBe('timeZone');
});

// 完整类型的虚构封存请求，空侧与非空侧只改变选择列表。
function memberCommand(draft: ReturnType<typeof scopeDraft>): UserEdit {
  const allocation = {
    ...scopeFields(draft),
    guardVersion: '42',
    reason: '调整',
    requestKey: 'sample-member',
    userId: 3,
  };
  return {
    accountVersion: '2',
    administrator: undefined,
    allocations: [allocation],
    directory: undefined,
    guardVersion: allocation.guardVersion,
    identityAction: undefined,
    personKey: undefined,
    reason: allocation.reason,
  };
}

it('无成员变化无 review 合法，结构化 review 正计数缺行不可确认', () => {
  const draft = scopeDraft(view, 'ASSIGN');
  const command = memberCommand(draft);
  const allocation = command.allocations?.[0];
  if (!allocation) throw new Error('缺少成员申请样本');
  allocation.choices = [];
  const base = {
    action: 'ASSIGN',
    context: view.context,
    roleId: 5,
    sourceVersion: 'v1',
    beforeCount: 0,
    beforeRows: [],
    afterCount: 0,
    afterRows: [],
  };
  const impact = {
    guardVersion: '42',
    allocations: [
      {
        members: '0',
        rules: '0',
        tasks: '0',
        until: allocation.until,
        review: base,
      },
    ],
  } as unknown as UserEditImpact;
  expect(validReview(command, impact, [draft])).toBe(true);
  // 选择非空时零行不能冒充合法空侧。
  expect(
    validReview(
      {
        ...command,
        allocations: [{ ...allocation, choices: scopeFields(draft).choices }],
      },
      impact,
      [draft],
    ),
  ).toBe(false);
  // 真正无成员变更的整单不需要成员核对。
  expect(
    validReview(
      { ...command, allocations: [] },
      { ...impact, allocations: [] },
      [],
    ),
  ).toBe(true);
  expect(
    validReview(
      command,
      {
        ...impact,
        allocations: [{ members: '0', rules: '0', tasks: '0' }],
      } as unknown as UserEditImpact,
      [draft],
    ),
  ).toBe(false);
  expect(
    validReview(
      command,
      {
        ...impact,
        allocations: [
          {
            members: '1',
            rules: '0',
            tasks: '0',
            review: { ...base, afterCount: 1, afterRows: undefined },
          },
        ],
      } as unknown as UserEditImpact,
      [draft],
    ),
  ).toBe(false);
});

// 不同事项可以包含同一对象，未勾选的事项不得参与取值。
it('同一对象跨事项按已选最早纳秒上限提交，起点不能与该上限相等', () => {
  const item = view.items?.[0];
  if (!item) throw new Error('缺少核准事项');
  const until = '2099-01-01T10:00:00.123456788Z';
  const items = [item, { ...item, id: 'edit', until }];
  const draft = scopeDraft({ ...view, items }, 'ASSIGN');
  draft.until = '2099-01-01T18:00:00';
  expect(scopeFields(draft).until).toBe(until);
  const first = draft.groups[0];
  if (!first) throw new Error('缺少第一组选择');
  first.ids = [];
  expect(scopeFields(draft).until).toBe(until);
  draft.from = '2099-01-01T10:00:00.123456787Z';
  expect(scopeProblem(draft, '42')).toBeUndefined();
  draft.from = until;
  expect(scopeProblem(draft, '42')).toBe('timeError');
});

// 缺失时区禁止 editScope 的浏览器默认值泄漏至授权草稿。
it('缺失账套时区时不回显浏览器墙钟', () => {
  expect(scopeDraft({ ...view, context: undefined }, 'ASSIGN')).toMatchObject({
    from: '',
    until: '',
  });
});

// 拟授行必须跟随封存请求的起点，组织收紧只允许提前截止。
it('预约与即时被替换时拒绝，撤回只接受匹配的合法空侧', () => {
  const draft = scopeDraft(view, 'ASSIGN');
  const command = memberCommand(draft);
  const allocation = command.allocations?.[0];
  if (!allocation) throw new Error('缺少成员申请样本');
  const line = {
    itemId: 'view',
    objectId: 'a',
    dateFrom: '2098-12-31',
    dateTo: '2098-12-31',
    from: allocation.from,
    until: allocation.until,
  };
  const review = {
    action: 'ASSIGN',
    context: view.context,
    roleId: 5,
    sourceVersion: 'v1',
    beforeCount: 0,
    afterCount: 1,
    afterRows: [line],
  };
  // 保留影响数、来源版本和请求期限，逐次只变更一个核对条件。
  function result(value?: object) {
    return {
      guardVersion: '42',
      allocations: [
        {
          members: '1',
          rules: '0',
          tasks: '0',
          until: line.until,
          review: value,
        },
      ],
    } as unknown as UserEditImpact;
  }
  expect(validReview(command, result(review), [draft])).toBe(true);
  const revoke = memberCommand(scopeDraft(view, 'REVOKE'));
  const zero = {
    ...review,
    action: 'REVOKE',
    beforeCount: 1,
    beforeRows: [line],
    afterCount: 0,
    afterRows: undefined,
  };
  expect(validReview(revoke, result(zero), [draft])).toBe(true);
  for (const bad of [
    undefined,
    { ...zero, roleId: 6 },
    { ...zero, sourceVersion: 'old' },
  ]) {
    expect(validReview(revoke, result(bad), [draft])).toBe(false);
  }
  for (const bad of [
    { from: '', immediate: true },
    { from: '2098-12-31T09:00:00Z' },
  ]) {
    expect(
      validReview(
        command,
        result({ ...review, afterRows: [{ ...line, ...bad }] }),
        [draft],
      ),
    ).toBe(false);
  }
});
