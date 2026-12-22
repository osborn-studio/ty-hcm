// 在 Holo 原树中验证历史列、业务办理与旧目录操作隔离。
import { flushPromises, mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import DirectoryGrid from '../../../directory/directory-grid.vue';

const grid = vi.hoisted(() => ({
  titles: [] as string[],
  reloadData: vi.fn(),
}));
vi.mock('@vben/locales', () => ({
  useI18n: () => ({ t: (key: string) => key }),
}));
vi.mock('../../../directory/business-actions.vue', () => ({
  default: { template: '<span />' },
}));
// 模拟共享表格的操作插槽，保留目录自己的按钮判断与行定位。
vi.mock('#/adapter/vxe-table', () => ({
  useVbenVxeGrid({
    gridOptions,
  }: {
    gridOptions: { columns: { title: string }[] };
  }) {
    grid.titles = gridOptions.columns.map(({ title }) => title);
    return [
      {
        template:
          '<div><slot name="actions" :row="{ id: 32, parentId: 0 }" /></div>',
      },
      { grid: { reloadData: grid.reloadData, setAllTreeExpand: vi.fn() } },
    ];
  },
}));

// 搜索可能临时提升节点，办理时必须使用原始上级。
const row = { id: 32, parentId: 8, name: '同名店', status: 'ON' };
function tree(businessTree: boolean) {
  return mount(DirectoryGrid, {
    props: {
      bookRole: false,
      business: false,
      businessTree,
      definitions: false,
      has: () => true,
      members: false,
      // 只传原树所需的当前组织行。
      options: { org: [row], permission: [], position: [], role: [], user: [] },
      resource: 'org',
      rows: [row],
      writable: true,
    },
  });
}

it('异步探测组织来源后，重建历史列时无需再次查询就能看见首批结果', async () => {
  grid.reloadData.mockClear();
  const view = tree(true);
  await flushPromises();
  expect(grid.reloadData).toHaveBeenCalledWith([{ ...row, parentId: 0 }]);
  view.unmount();
});

it('已接入历史目录的原树不提供通用编辑，显示业务属性并从真实节点进入核准办理', async () => {
  const view = tree(true);
  expect(view.find('[data-testid="edit"]').exists()).toBe(false);
  expect(grid.titles).toEqual(
    expect.arrayContaining([
      'name',
      'code',
      'orgCategory',
      'orgBrand',
      'orgOwner',
      'orgPeriod',
      'orgPath',
    ]),
  );
  await view.get('[data-testid="org-review"]').trigger('click');
  expect(view.emitted('review')).toEqual([[row]]);
  view.unmount();
});

it('尚未接入的企业沿用原组织列和编辑入口', async () => {
  const view = tree(false);
  expect(grid.titles).toEqual([
    'name',
    'code',
    'type',
    'leaderName',
    'sortOrder',
    'status',
    'actions',
  ]);
  expect(view.find('[data-testid="org-review"]').exists()).toBe(false);
  await view.get('[data-testid="edit"]').trigger('click');
  expect(view.emitted('edit')).toEqual([[row]]);
  view.unmount();
});
