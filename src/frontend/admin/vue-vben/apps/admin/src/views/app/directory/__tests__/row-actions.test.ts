// 每行只露一个主要动作，其余收进「更多」，有没有动作仍按原来的权限判断。
import { expect, it } from 'vitest';

import { rowActions } from '../row-actions';

const none = {
  bookRole: false,
  business: false,
  businessTree: false,
  definitions: false,
  inspectUser: false,
  members: false,
  resource: 'user' as const,
  writable: false,
};
const row = { id: 7, status: 'NORMAL' };

it('能改资料时主要动作是编辑，权限详情和业务办理收起', () => {
  expect(
    rowActions(row, {
      ...none,
      business: true,
      inspectUser: true,
      writable: true,
    }),
  ).toEqual({ main: 'edit', more: ['access-detail', 'business'], note: '' });
});

it('只能看时写只读，没有可做的事就不出现更多', () => {
  expect(rowActions(row, none)).toEqual({
    main: undefined,
    more: [],
    note: 'readonly',
  });
});

it('只有一个动作时直接露出来，不藏进更多', () => {
  const role = { id: 3, code: 'HR', protected: true, status: 'ON' };
  expect(
    rowActions(role, { ...none, members: true, resource: 'role' }),
  ).toEqual({ main: 'members', more: [], note: 'locked' });
});

it('企业角色先看详情，通用权限和成员收起', () => {
  const role = { id: 3, code: 'HR', status: 'ON', version: '2' };
  const made = rowActions(role, {
    ...none,
    bookRole: true,
    definitions: true,
    members: true,
    resource: 'role',
    writable: true,
  });
  expect(made.main).toBe('role-detail');
  expect(made.more).toContain('members');
  expect(made.note).toBe('');
});

it('历史组织只从启用的节点发起变更', () => {
  const rules = {
    ...none,
    businessTree: true,
    resource: 'org' as const,
    writable: true,
  };
  expect(rowActions({ id: 1, status: 'ON' }, rules).main).toBe('org-review');
  expect(rowActions({ id: 1, status: 'OFF' }, rules)).toMatchObject({
    main: undefined,
    note: 'readonly',
  });
});
