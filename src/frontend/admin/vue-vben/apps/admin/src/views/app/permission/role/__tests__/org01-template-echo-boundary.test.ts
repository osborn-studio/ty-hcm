// 01-03 只读模板回显的高级核对信息只随模板读取资格出现：可读不可管时回显，读取拒绝或资格收回时不回显。
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import RoleWorkspace from '../role-workspace.vue';

vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));
// 模板回显只依赖角色及目录。独立负责人面板由专门的用例核对。
vi.mock('../steward-panel.vue', () => ({
  default: { template: '<div data-testid="steward-panel"></div>' },
}));
const service = vi.hoisted(() => ({
  ReadTemplate: vi.fn(),
  PreviewDefinition: vi.fn(),
  ApplyDefinition: vi.fn(),
  PreviewTemplate: vi.fn(),
  ApplyTemplate: vi.fn(),
}));
vi.mock('#/api/composables/enterprise-roles', () => ({
  enterpriseRoles: service,
}));

// 形态取自后端受控目录：五维均为编码，只有事项和对象带展示名。
const item = {
  id: 'schedule.view',
  name: '查看排班',
  resource: 'schedule',
  action: 'view',
  fields: [{ name: 'wage', uses: ['masked'] }],
  flow: 'review',
  node: 'manager',
  states: ['STATELESS'],
  objects: [{ id: 'river', name: '滨江店', kind: 'STORE', group: 'day' }],
};
// 读取被拒时不得随任何回显泄露的目录原码。
const codes = [
  'schedule',
  'view',
  'STORE',
  'STATELESS',
  'river',
  'wage',
  'masked',
  'review',
  'manager',
];
const row = {
  id: 7,
  name: '店长',
  code: 'store_lead',
  state: 'ENABLED',
  kind: 'CUSTOM',
  description: '本店',
  version: '2',
};
const rule = {
  bookId: '6',
  sourceVersion: 'v3',
  itemId: 'schedule.view',
  objectIds: ['river'],
  until: '2099-12-31T10:00:00Z',
};
const template = {
  role: row,
  catalogs: [{ bookId: '6', sourceVersion: 'v3', items: [item] }],
  current: [rule],
  copyable: [rule],
  defaults: [],
  history: [],
  defaultVersion: 'v3',
  revision: 'verified',
};
const draft = {
  ...row,
  id: 9,
  code: 'staff:shop',
  name: '副店长',
  kind: 'CUSTOM',
  state: 'DRAFT',
  version: '1',
};
const counts = { members: '1', rules: '0', tasks: '0', guardVersion: '81' };
const global = { stubs: { ADrawer: { template: '<div><slot /></div>' } } };

beforeEach(() => vi.resetAllMocks());

// 只替换抽屉外壳，挂载实际角色工作区。
async function open(writable: boolean) {
  const view = mount(RoleWorkspace, { props: { row, writable }, global });
  await flushPromises();
  return view;
}

it('有模板读取资格但只读：回显五维条件供核对，不开放角色编码和模板操作', async () => {
  service.ReadTemplate.mockResolvedValue(template);
  const view = await open(false);
  const echo = view.get('[data-testid="role-dimensions"]').text();
  for (const value of [
    'schedule',
    'view',
    'STORE',
    '滨江店',
    'day',
    'wage',
    'masked',
    'review',
    'manager',
    'STATELESS',
  ])
    expect(echo).toContain(value);
  // 角色编码与模板操作仍只对可管身份开放。
  expect(view.find('[data-testid="role-advanced"]').exists()).toBe(false);
  expect(view.find('[data-role-action]').exists()).toBe(false);
  expect(service.PreviewTemplate).not.toHaveBeenCalled();
  expect(service.ApplyTemplate).not.toHaveBeenCalled();
  view.unmount();
});

it.each([
  [403, 'templateDenied'],
  [503, 'failed'],
] as const)(
  '模板读取 %s：不回显规则、不泄露原码，保留目录且不注销',
  async (code, expected) => {
    service.ReadTemplate.mockRejectedValueOnce({ code });
    const view = await open(true);
    expect(view.get('[data-testid="template-error"]').text()).toBe(expected);
    expect(view.find('[data-testid="role-dimensions"]').exists()).toBe(false);
    for (const value of codes) expect(view.text()).not.toContain(value);
    expect(view.find('[data-role-action]').exists()).toBe(false);
    expect(view.emitted('denied')).toBeUndefined();
    view.unmount();
  },
);

it('复制期间模板资格收回：再次读取被拒后不回显旧模板，也不进入复制确认', async () => {
  service.ReadTemplate.mockResolvedValueOnce(template);
  service.PreviewDefinition.mockResolvedValue({ ...counts, row: draft });
  service.ApplyDefinition.mockResolvedValue(draft);
  const view = await open(true);
  await view.get('[data-role-action="COPY"]').trigger('click');
  await view.get('[data-testid="role-name"]').setValue(draft.name);
  await view.get('[data-testid="role-code"]').setValue(draft.code);
  await view.get('[data-testid="role-description"]').setValue('负责门店排班');
  await view.get('[data-testid="role-preview"]').trigger('click');
  await flushPromises();
  service.ReadTemplate.mockRejectedValueOnce({ code: 403 });
  await view.get('[data-testid="role-confirm"]').trigger('click');
  await flushPromises();
  expect(service.ApplyDefinition).toHaveBeenCalledOnce();
  // 草稿创建成功不等于可以继续复制：旧模板不回显，也不出现复制确认。
  expect(view.get('[data-testid="template-error"]').text()).toBe(
    'templateDenied',
  );
  expect(view.find('[data-testid="role-dimensions"]').exists()).toBe(false);
  for (const value of codes) expect(view.text()).not.toContain(value);
  expect(view.find('[data-role-action="TEMPLATE"]').exists()).toBe(false);
  expect(service.PreviewTemplate).not.toHaveBeenCalled();
  view.unmount();
});
