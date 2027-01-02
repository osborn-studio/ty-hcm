// 角色影响先写后果和改前改后，再写影响数量。
import { mount } from '@vue/test-utils';
import { Button } from 'ant-design-vue';
import { expect, it, vi } from 'vitest';

import { roleChanges } from '../role-changes';
import RoleImpact from '../role-impact.vue';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

// 虚构角色，改前为启用状态。
const row = {
  code: 'custom:8',
  description: '核对本店排班',
  id: 8,
  kind: 'CUSTOM',
  name: '激活经办',
  state: 'ENABLED',
  version: '4',
};
const counts = { guardVersion: '2', members: '3', rules: '0', tasks: '1' };

/** 挂载影响页。 */
function open(action: 'ARCHIVE' | 'DISABLE' | 'EDIT', impact = {}) {
  return mount(RoleImpact, {
    global: { components: { AButton: Button } },
    props: {
      action,
      changes: roleChanges(action, row, { ...row, name: '排班经办' }),
      impact: { ...counts, ...impact },
      name: row.name,
      pending: false,
    },
  });
}

it('启停和归档写状态变化，编辑只列改过的字段', () => {
  expect(roleChanges('DISABLE', row)).toEqual([
    {
      after: 'hcm.state.DISABLED',
      before: 'hcm.state.ENABLED',
      label: 'hcm.role.status',
    },
  ]);
  expect(roleChanges('EDIT', row, { ...row, name: '排班经办' })).toEqual([
    { after: '排班经办', before: '激活经办', label: 'hcm.role.name' },
  ]);
  expect(roleChanges('CREATE')).toEqual([]);
});

it('停用前用提醒写清影响并列出改前改后', () => {
  const view = open('DISABLE');
  expect(view.get('.os-notice-warn').text()).toBe('hcm.impact.DISABLE');
  expect(view.get('.os-change').text()).toContain('hcm.state.DISABLED');
});

it('归档写明之后不能撤回', () => {
  const view = open('ARCHIVE', { members: '0', tasks: '0' });
  expect(view.get('.os-notice-warn').text()).toContain('osAccess.hcm.noUndo');
});

it('没读到的数量不写 0，也不能确认', () => {
  const view = open('DISABLE', { members: undefined });
  const facts = view
    .findAll('dl > div')
    .map((item) => [item.get('dt').text(), item.get('dd').text()]);
  expect(facts).toContainEqual(['hcm.role.members', 'osAccess.hcm.unread']);
  expect(facts).toContainEqual(['hcm.role.rules', '0']);
  expect(
    (view.get('[data-action="confirm"]').element as HTMLButtonElement).disabled,
  ).toBe(true);
});
