// 验证实际交给 VxeGrid 的列标题，通用目录计数不得暗示包含业务模板。
import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import DirectoryGrid from '../directory-grid.vue';

const grid = vi.hoisted(() => ({ title: '', locale: 'zh-CN' }));
vi.mock('@vben/locales', () => ({
  useI18n: ({
    messages,
  }: {
    messages: Record<string, Record<string, string>>;
  }) => ({
    t: (key: string) => messages[grid.locale]?.[key],
  }),
}));
vi.mock('../business-actions.vue', () => ({
  default: { template: '<span />' },
}));
vi.mock('#/adapter/vxe-table', () => ({
  useVbenVxeGrid({
    gridOptions,
  }: {
    gridOptions: { columns: { field: string; title: string }[] };
  }) {
    grid.title =
      gridOptions.columns.find(({ field }) => field === 'permissionIds')
        ?.title ?? '';
    return [{ template: '<div />' }, {}];
  },
}));

it.each([
  ['zh-CN', true, '通用权限数'],
  ['en-US', true, 'General permissions'],
  ['zh-CN', false, '授权项'],
  ['en-US', false, 'Permissions'],
] as const)(
  '角色列表 %s 选账 %s 标识原权限树的计数',
  (locale, bookRole, expected) => {
    grid.locale = locale;
    const view = mount(DirectoryGrid, {
      props: {
        bookRole,
        business: false,
        definitions: bookRole,
        has: () => true,
        members: false,
        options: { org: [], permission: [], position: [], role: [], user: [] },
        resource: 'role',
        rows: [],
        writable: false,
      },
    });
    expect(grid.title).toBe(expected);
    view.unmount();
  },
);
