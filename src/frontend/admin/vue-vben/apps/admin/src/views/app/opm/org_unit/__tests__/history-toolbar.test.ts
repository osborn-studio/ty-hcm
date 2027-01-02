// 业务日、历史责任和候选差异只展示当前授权的同一批快照。
import type { OrgTree } from '#/api/composables/enterprise-org';

import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import HistoryToolbar from '../history-toolbar.vue';

vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));

// 不将企业业务日转换为浏览器时区。
const tree = {
  day: '2026-01-15',
  today: '2026-01-20',
  timeZone: 'Asia/Shanghai',
  items: [{ node: { id: 32, code: 'A' }, pathName: '集团 / 南店' }],
  differences: [
    { orgId: 32, kind: 'CHANGED', before: '原部门', after: '现部门' },
  ],
};
const facts = {
  people: 1,
  employments: 1,
  segments: 2,
  costs: 3,
  postings: 1,
  parties: [
    {
      orgId: 32,
      duty: 'PAYOR',
      party: '企业甲',
      from: '2026-01-01',
      until: '2026-02-01',
      revision: '8',
    },
  ],
};
// 详情容器替身保留实际开关。
function toolbar(extra: object) {
  return mount(HistoryToolbar, {
    props: { tree: { ...tree, ...extra } as OrgTree },
    global: { stubs: { ADrawer: { template: '<div><slot /></div>' } } },
  });
}
it('默认企业日期以原业务日回读，允许指定未来预查或返回今天', async () => {
  const view = toolbar({});
  const date = view.get('[data-testid="org-day"]');
  expect((date.element as HTMLInputElement).value).toBe(tree.day);
  expect(view.text()).toContain('北京时间');
  expect(view.text()).not.toContain(tree.timeZone);
  expect(view.text()).toContain('orgReadonly');
  await date.setValue('2026-02-01');
  await view.get('[data-testid="org-today"]').trigger('click');
  expect(view.emitted('observe')).toEqual([['2026-02-01'], ['']]);
  view.unmount();
});
it.each([
  {},
  { facts: { pending: true } },
  { facts: { issue: 'MISSING' } },
  { facts: { issue: 'CONFLICT' } },
])('资料未齐或冲突没有数字零兜底 %o', async (extra) => {
  const view = toolbar(extra);
  await view.get('[data-testid="org-summary"]').trigger('click');
  expect(view.find('[data-testid="org-counts"]').exists()).toBe(false);
  expect(view.get('[data-testid="org-issue"]').text()).toBeTruthy();
  view.unmount();
});
it('同一快照显示去重人数、任职段、责任方生效区间以及新旧候选差异', async () => {
  const view = toolbar({ facts });
  await view.get('[data-testid="org-summary"]').trigger('click');
  const counts = view.get('[data-testid="org-counts"]').text();
  for (const value of [
    'orgPeople',
    'orgEmployments',
    'orgSegments',
    '1',
    '2',
    '3',
  ])
    expect(counts).toContain(value);
  const parties = view.get('[data-testid="org-parties"]').text();
  for (const value of [
    '集团 / 南店',
    'orgDuties.PAYOR',
    '企业甲',
    '2026-01-01',
    '2026-01-31',
  ])
    expect(parties).toContain(value);
  expect(parties).not.toContain('2026-02-01');
  const changes = view.get('[data-testid="org-differences"]').text();
  expect(changes).not.toContain('#32');
  for (const value of ['集团 / 南店', 'orgChanges.CHANGED', '原部门', '现部门'])
    expect(changes).toContain(value);
  view.unmount();
});
