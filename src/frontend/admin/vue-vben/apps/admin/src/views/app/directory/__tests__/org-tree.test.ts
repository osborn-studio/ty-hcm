// 组织树：缩进、选中、展开收起和键盘走动。
import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import OrgPicker from '../org-picker.vue';
import OrgTree from '../org-tree.vue';

vi.mock('@vben/locales', () => ({
  useI18n: () => ({ t: (key: string) => key }),
}));

// 集团下两个品牌，第一个品牌下一家店。
const nodes = [
  {
    key: 1,
    title: '合成集团',
    children: [
      {
        key: 2,
        title: '品牌甲',
        children: [{ key: 3, title: '一店', children: [] }],
      },
      { key: 4, title: '品牌乙', children: [] },
    ],
  },
];

// 挂到页面上才能核对真实焦点。
function tree(open = [1, 2], selected = 1) {
  return mount(OrgTree, {
    attachTo: document.body,
    props: { label: '企业组织', nodes, open, prefix: 'org-node', selected },
  });
}

it('用树的标签读出层级、展开和选中，每深一层缩一格', () => {
  const view = tree();
  expect(view.get('[role="tree"]').attributes('aria-label')).toBe('企业组织');
  const shop = view.get('[data-testid="org-node-3"]');
  expect(shop.attributes()).toMatchObject({
    'aria-level': '3',
    'aria-selected': 'false',
    role: 'treeitem',
  });
  expect(shop.attributes('style')).toContain('--org-depth: 2');
  expect(shop.attributes('aria-expanded')).toBeUndefined();
  const root = view.get('[data-testid="org-node-1"]');
  expect(root.attributes('aria-expanded')).toBe('true');
  expect(root.attributes('aria-selected')).toBe('true');
  view.unmount();
});

it('收起的下级不出现，点箭头只展开不选中，点名称才选中', async () => {
  const view = tree([1]);
  expect(view.find('[data-testid="org-node-3"]').exists()).toBe(false);
  await view.get('[data-testid="org-node-2"] .org-tree-arrow').trigger('click');
  expect(view.emitted('update:open')).toEqual([[[1, 2]]]);
  expect(view.emitted('select')).toBeUndefined();
  await view.get('[data-testid="org-node-2"]').trigger('click');
  expect(view.emitted('select')).toEqual([[2]]);
  view.unmount();
});

it('整棵树只占一个 Tab 位，上下左右和回车能走完', async () => {
  const view = tree();
  expect(view.findAll('[tabindex="0"]')).toHaveLength(1);
  const press = async (key: string) => {
    await view.get('[tabindex="0"]').trigger('keydown', { key });
  };
  const focused = () => (document.activeElement as HTMLElement).dataset.testid;
  await press('ArrowDown');
  expect(focused()).toBe('org-node-2');
  await press('ArrowRight');
  expect(focused()).toBe('org-node-3');
  await press('ArrowLeft');
  expect(focused()).toBe('org-node-2');
  await press('End');
  expect(focused()).toBe('org-node-4');
  await press('Home');
  expect(focused()).toBe('org-node-1');
  // 已展开的节点按左键先收起，焦点不动。
  await press('ArrowLeft');
  expect(view.emitted('update:open')).toEqual([[[2]]]);
  // 右键重新展开，再往下走到第一个下级。
  await press('ArrowRight');
  await press('ArrowDown');
  await press('Enter');
  expect(view.emitted('select')?.at(-1)).toEqual([2]);
  view.unmount();
});

it('窄屏收成一个按钮，写明当前组织，选完收起', async () => {
  const view = mount(OrgPicker, {
    props: {
      all: '全部组织',
      current: '品牌甲',
      label: '组织架构',
      nodes,
      prefix: 'branch',
      selected: 2,
    },
  });
  const toggle = view.get('[data-testid="branch-toggle"]');
  expect(toggle.text()).toContain('品牌甲');
  expect(toggle.attributes('aria-expanded')).toBe('false');
  await toggle.trigger('click');
  expect(toggle.attributes('aria-expanded')).toBe('true');
  // 新来的组织默认都展开，不用一层层点。
  await view.get('[data-testid="branch-3"]').trigger('click');
  expect(view.emitted('select')).toEqual([[3]]);
  expect(toggle.attributes('aria-expanded')).toBe('false');
  await view.get('[data-testid="branch-all"]').trigger('click');
  expect(view.emitted('select')?.at(-1)).toEqual([undefined]);
  view.unmount();
});
