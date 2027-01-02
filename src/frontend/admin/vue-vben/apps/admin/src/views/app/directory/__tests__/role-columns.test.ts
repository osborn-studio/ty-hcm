// 验证实际交给 VxeGrid 的列标题，通用目录计数不得暗示包含业务模板。
import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import DirectoryGrid from '../directory-grid.vue';

const grid = vi.hoisted(() => ({
  title: '',
  locale: 'zh-CN',
  columns: [] as {
    field: string;
    fixed?: string;
    minWidth?: number;
    title: string;
    width?: number;
  }[],
}));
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
    gridOptions: {
      columns: { field: string; fixed?: string; title: string }[];
    };
  }) {
    grid.columns = gridOptions.columns;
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

it.each(['position', 'user'] as const)(
  '%s 列表固定获权操作列并为长名称保留可读空间',
  (resource) => {
    const view = mount(DirectoryGrid, {
      props: {
        bookRole: false,
        business: false,
        definitions: false,
        has: () => true,
        inspectUser: resource === 'user',
        members: false,
        options: { org: [], permission: [], position: [], role: [], user: [] },
        resource,
        rows: [],
        writable: true,
      },
    });
    const actions = grid.columns.find(({ field }) => field === 'actions');
    expect(actions).toMatchObject({ fixed: 'right' });
    expect(actions?.width).toBeGreaterThan(0);
    expect(grid.columns[0]).toMatchObject({ showOverflow: false });
    expect(grid.columns[0]?.minWidth).toBeGreaterThanOrEqual(200);
    view.unmount();
  },
);

it('登录名和编码写在名称下面，窄屏少占一列', () => {
  grid.locale = 'zh-CN';
  const view = mount(DirectoryGrid, {
    props: {
      bookRole: false,
      business: false,
      definitions: false,
      has: () => true,
      members: false,
      options: { org: [], permission: [], position: [], role: [], user: [] },
      resource: 'user',
      rows: [],
      writable: true,
    },
  });
  expect(grid.columns.map(({ field }) => field)).toEqual([
    'realname',
    'orgUnitIds',
    'positionIds',
    'roleIds',
    'status',
    'actions',
  ]);
  view.unmount();
});
