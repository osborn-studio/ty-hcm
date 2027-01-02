// 角色模板回显五维条件，旧版本不能借用当前目录的字段或审批节点。
import type {
  RoleTemplate,
  TemplateRule,
} from '#/api/composables/enterprise-roles';

import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import RuleText from '../../permission/role/rule-text.vue';
import { zoneLabel } from '../../presentation';

vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));
const item = {
  id: 'approve',
  name: '异常处理',
  resource: '考勤',
  action: '复核',
  fields: [{ name: '工号', uses: ['尾号查看'] }],
  flow: '退回',
  node: '初审',
  states: ['待确认'],
  objects: [
    { id: '1', name: '甲店', kind: '门店', group: '一组' },
    { id: '2', name: '乙店', kind: '门店' },
  ],
};
const target = {
  catalogs: [{ bookId: '2', sourceVersion: 'v3', items: [item] }],
} as RoleTemplate;
const rule = {
  bookId: '2',
  itemId: 'approve',
  objectIds: ['1'],
  sourceVersion: 'v3',
  until: '2099-01-02T00:00:00Z',
} as TemplateRule;

it('展示菜单资源、原子动作、已选范围、工资组和字段流程，不展示其他对象', () => {
  const view = mount(RuleText, { props: { target, rule } });
  const text = view.get('[data-testid="role-dimensions"]').text();
  for (const value of [
    '考勤',
    '复核',
    '甲店',
    '门店',
    '一组',
    '工号',
    '尾号查看',
    '退回',
    '初审',
    '待确认',
  ])
    expect(text).toContain(value);
  expect(text).not.toContain('乙店');
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const stamp = new Date(rule.until ?? '');
  // zoneLabel 只收日期。时刻标签可带 UTC 偏移，但不能把时区编码当成中文名。
  const label = zoneLabel(zone, 'zh-CN', rule.until?.slice(0, 10));
  expect(view.text()).toContain(label);
  const withoutOffset = view.text().replaceAll('UTC+00:00', '');
  if (label !== zone) expect(withoutOffset).not.toContain(zone);
  if (zone === 'UTC') expect(view.text()).toContain('UTC+00:00');
  expect(view.text()).toContain(
    `${String(stamp.getHours()).padStart(2, '0')}:00:00`,
  );
  view.unmount();
});
it('回看历史授权不能借用其他版本的核准项', () => {
  const view = mount(RuleText, {
    props: { target, rule: { ...rule, sourceVersion: 'v2' } },
  });
  expect(view.text()).not.toContain('工号');
  expect(view.text()).not.toContain('甲店');
  view.unmount();
});
