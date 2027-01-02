// 通用目录角色和已选账套业务分配保持独立，新增与换绑不会复用原人员范围。
import type { HcmAllocationView } from '#/api';

import { expect, it } from 'vitest';

import { bookUserChange } from '../../../../directory/model';
import { editorChange, editorIssue, initialIntent } from '../editor';
import {
  availableRoles,
  scopeDraft,
  scopeProblem,
  scopeTarget,
} from '../user-scope';

const row = { id: 7, version: '1001', roleIds: [4, 15] };
const account = { ...row, personKey: 'staff', version: '28', status: 'NORMAL' };
const editor = {
  account,
  context: { bookId: '1', timeZone: 'Asia/Shanghai', evaluatedAt: '' },
  guardVersion: '42',
};
const until = '2098-01-01T00:00:00Z';
const item = {
  id: 'read',
  name: '查看',
  objects: [
    { id: 'a', name: '甲', kind: 'unit', group: 'G', key: 'A' },
    { id: 'b', name: '乙', kind: 'unit', group: 'G', key: 'B' },
  ],
  dateFrom: '',
  dateTo: '',
  limit: ['a'],
  selected: ['a'],
  until: '2099-01-01T00:00:00Z',
  usable: true,
};
const view: HcmAllocationView = {
  context: { bookId: '1', timeZone: 'Asia/Shanghai', evaluatedAt: '' },
  guardVersion: '42',
  roleId: 15,
  roleName: '管理层',
  userId: 7,
  assigned: true,
  from: '',
  until,
  items: [item],
  sourceVersion: 'v3',
};
it('同步更改通用角色时仅提交未被本次分配管理的角色', () => {
  const intent = {
    ...initialIntent(),
    reason: '调整',
    allocations: [scopeDraft(view, 'ASSIGN')],
  };
  const input = bookUserChange(row, { ...row, roleIds: [4, 15, 22] }, 'key');
  const command = editorChange(editor, intent, row, input);
  expect(command.directory?.data?.roleIds).toEqual([4, 22]);
});

it('已有账号首次关联或换绑不继承原角色，仅提交独立勾选的新身份角色', () => {
  const input = bookUserChange(row, { ...row, roleIds: [4, 15, 21] }, 'n');
  for (const identity of ['BIND', 'REBIND']) {
    const intent = {
      ...initialIntent(),
      identity,
      personKey: 'new',
      reason: '更换人员',
    };
    expect(
      editorChange(editor, intent, row, input).directory?.data?.roleIds,
    ).toBeUndefined();
    const draft = { ...intent, freshRoles: [9] };
    const changed = editorChange(editor, draft, row, undefined);
    expect(changed.directory?.data?.roleIds).toEqual([9]);
    expect(changed.directory?.updateMask).toEqual(['roleIds']);
  }
});

it('预设业务角色和自定义角色均可选，系统管理员、停用或已选角色不能追加', () => {
  const roles = [
    { id: 1, status: 'ON', protected: true, code: 'platform:admin' },
    { id: 2, status: 'ON', protected: true, code: 'hcm:hr' },
    { id: 3, status: 'ON', code: 'shop' },
    { id: 4, status: 'OFF', code: 'old' },
  ];
  expect(availableRoles(roles, []).map((r) => r.value)).toEqual([2, 3]);
  expect(availableRoles(roles, [2]).map((r) => r.value)).toEqual([3]);
});

it('换绑及新建只查上限，不预选原人员的任何对象或期限', () => {
  expect(scopeTarget(account, '')).toBe(7);
  expect(scopeTarget(account, 'REBIND')).toBe(0);
  expect(scopeTarget(undefined, 'BIND')).toBe(0);
  const entry = scopeDraft({ ...view, userId: 0 }, 'ASSIGN');
  expect(entry.groups[0]?.ids).toEqual([]);
  expect(entry.until).toBe('');
  expect(scopeProblem(entry, '42')).toBe('timeError');
  entry.until = until;
  expect(scopeProblem(entry, '42')).toBeUndefined();
  entry.groups[0]?.ids.push('b');
  expect(scopeProblem(entry, '42')).toBe('outside');
});

it('拒绝版本过期、对象失效和不成对的业务日期', () => {
  const entry = scopeDraft(view, 'ASSIGN');
  expect(scopeProblem(entry, '41')).toBe('stale');
  expect(scopeProblem(entry, '42')).toBeUndefined();
  const group = entry.groups[0];
  if (!group) throw new Error('未读到原有范围');
  group.dateFrom = '2026-07-01';
  expect(scopeProblem(entry, '42')).toBe('datesError');
  expect(
    scopeProblem(
      scopeDraft({ ...view, items: [{ ...item, usable: false }] }, 'ASSIGN'),
      '42',
    ),
  ).toBe('outside');
});

it('关联时通用角色与多项业务分配同送，业务角色只进入 allocations，不覆盖未改关系', () => {
  const entry = scopeDraft({ ...view, userId: 0, roleId: 18 }, 'ASSIGN');
  entry.until = until;
  entry.groups[0]?.ids.push('a');
  const intent = {
    ...initialIntent(),
    identity: 'BIND',
    personKey: 'staff',
    reason: '入职',
    freshRoles: [6, 18],
    allocations: [entry],
  };
  // 开户不能顺带对人，能直接对应的只剩授权目录已登记、还没对应过的账号。
  const fresh = {
    account: { id: 7, status: 'NORMAL', version: '28' },
    administrator: { personKey: 'staff', self: false },
    context: view.context,
    guardVersion: '42',
  };
  expect(editorIssue(fresh, intent)).toBeUndefined();
  const input = bookUserChange(row, { ...row, roleIds: [6, 18] }, 'n');
  const command = editorChange(fresh, intent, row, input);
  expect(command.directory?.data?.roleIds).toEqual([6]);
  expect(command.allocations?.[0]).toMatchObject({
    action: 'ASSIGN',
    roleId: 18,
    guardVersion: '42',
    sourceVersion: 'v3',
    choices: [{ itemId: 'read', objectIds: ['a'] }],
  });
  entry.groups[0]?.ids.splice(0);
  expect(command.allocations?.[0]?.choices?.[0]?.objectIds).toEqual(['a']);
});

it('单笔撤销与另一个角色调整不动其他目录字段，也不发送角色上限', () => {
  const intent = {
    ...initialIntent(),
    reason: '调整分工',
    allocations: [
      scopeDraft(view, 'REVOKE'),
      scopeDraft({ ...view, roleId: 18 }, 'ASSIGN'),
    ],
  };
  const input = bookUserChange(row, { ...row, roleIds: [4, 18] }, 'n');
  const command = editorChange(editor, intent, row, input);
  expect(command.directory?.updateMask).toEqual([]);
  expect(command.directory?.data?.roleIds).toBeUndefined();
  expect(command.allocations?.map((i) => i.action)).toEqual([
    'REVOKE',
    'ASSIGN',
  ]);
  expect(command.allocations?.[0]?.choices).toBeUndefined();
  expect(command.allocations?.[0]?.requestKey).toBe(
    command.directory?.requestKey,
  );
  expect(command.allocations?.[1]?.userId).toBe(7);
});
