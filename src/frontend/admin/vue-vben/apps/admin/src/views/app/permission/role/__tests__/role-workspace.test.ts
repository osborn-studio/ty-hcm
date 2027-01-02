// 挂载实际抽屉主体，核对预设保护、两次确认与复制期间的目标角色版本。
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import DefinitionEditor from '../definition-editor.vue';
import RoleWorkspace from '../role-workspace.vue';

vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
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
vi.mock('../steward-panel.vue', () => ({
  default: { template: '<div data-testid="steward-panel"></div>' },
}));

const row = {
  id: 7,
  name: 'HR 专员',
  code: 'hcm:hr',
  state: 'ENABLED',
  kind: 'PRESET',
  description: '在职管理',
  version: '2',
};
const draft = {
  ...row,
  id: 9,
  code: 'staff:shop',
  name: '店长',
  kind: 'CUSTOM',
  state: 'DRAFT',
  version: '1',
};
const rule = {
  bookId: '5',
  sourceVersion: '1',
  itemId: 'schedule',
  objectIds: ['18'],
  until: new Date(Date.now() + 86_400_000).toISOString(),
};
const catalogs = [
  {
    bookId: '5',
    sourceVersion: '1',
    items: [
      { id: 'schedule', name: '排班', objects: [{ id: '18', name: '本店' }] },
    ],
  },
];
const source = {
  role: row,
  catalogs,
  current: [rule],
  copyable: [rule],
  defaultVersion: '3',
  revision: 'verified',
};
const counts = { members: '1', rules: '0', tasks: '0', guardVersion: '81' };
const global = {
  stubs: {
    ADrawer: { template: '<div><slot /></div>' },
    StewardPanel: { template: '<div data-testid="steward-panel"></div>' },
  },
};

describe('holo 角色详情', () => {
  beforeEach(() => {
    vi.resetAllMocks();
    // 创建草稿将推进企业版本，初次详情与复制预览不得共用旧修订。
    service.ReadTemplate.mockResolvedValueOnce({
      ...source,
      revision: 'before-create',
    });
  });

  it('预设身份受保护，核准恢复和复制仍可见，取消不发起写入', async () => {
    const view = mount(RoleWorkspace, {
      props: { row, writable: true },
      global,
    });
    await flushPromises();
    for (const action of ['EDIT', 'ENABLE', 'DISABLE', 'DELETE', 'ARCHIVE']) {
      expect(view.find(`[data-role-action="${action}"]`).exists()).toBe(false);
    }
    expect(view.find('[data-role-action="COPY"]').exists()).toBe(true);
    await view.get('[data-role-action="RESTORE"]').trigger('click');
    await view.get('[data-testid="role-cancel"]').trigger('click');
    expect(service.ApplyTemplate).not.toHaveBeenCalled();
    view.unmount();
  });

  it('业务角色详情只读时不开放编辑、复制及恢复', async () => {
    const view = mount(RoleWorkspace, {
      props: { row, writable: false },
      global,
    });
    await flushPromises();
    expect(view.text()).toContain(row.name);
    expect(view.find('[data-role-action]').exists()).toBe(false);
    expect(view.find('[data-testid="steward-panel"]').exists()).toBe(false);
    view.unmount();
  });

  it('复制先提交无授权草稿，再核对可转授项和新角色版本后独立发布', async () => {
    service.ReadTemplate.mockResolvedValueOnce({
      role: draft,
      catalogs,
      revision: 'draft',
      current: [],
    });
    service.ReadTemplate.mockResolvedValueOnce(source);
    service.PreviewDefinition.mockResolvedValue({ ...counts, row: draft });
    service.ApplyDefinition.mockResolvedValue(draft);
    service.PreviewTemplate.mockResolvedValue({
      ...counts,
      books: '1',
      ranges: '1',
      after: [rule],
    });
    service.ApplyTemplate.mockResolvedValue({
      ...counts,
      books: '1',
      ranges: '1',
      after: [rule],
    });
    const view = mount(RoleWorkspace, {
      props: { row, writable: true },
      global,
    });
    await flushPromises();
    const click = async (name: string) => {
      await view.get(`[data-testid="role-${name}"]`).trigger('click');
      await flushPromises();
    };
    await view.get('[data-role-action="COPY"]').trigger('click');
    await view.get('[data-testid="role-name"]').setValue(draft.name);
    await view.get('[data-testid="role-code"]').setValue(draft.code);
    await view.get('[data-testid="role-description"]').setValue('负责门店排班');
    await click('preview');
    expect(service.ApplyDefinition).not.toHaveBeenCalled();
    await click('confirm');
    expect(service.ApplyDefinition).toHaveBeenCalledWith(
      expect.objectContaining({ id: 0, action: 'CREATE', code: draft.code }),
    );
    expect(service.ApplyTemplate).not.toHaveBeenCalled();
    await view.get('[data-testid="role-reason"]').setValue('复制排班');
    await click('preview');
    expect(service.ApplyTemplate).not.toHaveBeenCalled();
    await click('confirm');
    expect(service.ApplyTemplate).toHaveBeenCalledWith(
      expect.objectContaining({
        action: 'COPY',
        roleId: 9,
        sourceId: 7,
        sourceRevision: 'verified',
        expectedVersion: '1',
        guardVersion: '81',
        rules: [rule],
      }),
    );
    view.unmount();
  });

  it('角色配置有稿取消先确认，继续保留输入，放弃才关闭且全程零写', async () => {
    const view = mount(RoleWorkspace, {
      props: { row, writable: true },
      global,
    });
    await flushPromises();
    await view.get('[data-role-action="COPY"]').trigger('click');
    await view.get('[data-testid="role-name"]').setValue('门店培训专员');
    await view.get('[data-testid="role-description"]').setValue('负责培训');
    view.getComponent(DefinitionEditor).vm.$emit('cancel');
    await view.vm.$nextTick();
    expect(view.get('[data-testid="drawer-discard"]').isVisible()).toBe(true);
    expect(view.emitted('close')).toBeUndefined();
    await view.get('[data-testid="drawer-continue"]').trigger('click');
    expect(
      view.get<HTMLInputElement>('[data-testid="role-name"]').element.value,
    ).toBe('门店培训专员');
    view.getComponent(DefinitionEditor).vm.$emit('cancel');
    await view.vm.$nextTick();
    await view.get('[data-testid="drawer-discard-confirm"]').trigger('click');
    expect(view.emitted('close')).toHaveLength(1);
    expect(service.ApplyDefinition).not.toHaveBeenCalled();
    expect(service.ApplyTemplate).not.toHaveBeenCalled();
    view.unmount();
  });
});

// 目录与跨账套模板分别核准，模板错误不能抹去目录，也不能伪装成已核实的空权限。
it.each([
  [403, 'templateDenied'],
  [503, 'failed'],
] as const)(
  '模板读取 %s 仍可看已授权基础管理和成员，禁止模板操作',
  async (code, expected) => {
    service.ReadTemplate.mockReset().mockRejectedValueOnce({ code });
    const admin = { ...row, code: 'platform:admin', name: '系统管理员' };
    const view = mount(RoleWorkspace, {
      props: { row: admin, writable: true, showMembers: true },
      global,
    });
    await flushPromises();
    expect(view.get('[data-testid="role-base"]').text()).toContain('baseAdmin');
    expect(view.text()).toContain(expected);
    expect(view.find('[data-testid="steward-panel"]').exists()).toBe(true);
    expect(view.text()).not.toContain('extraEmpty');
    expect(view.find('[data-role-action]').exists()).toBe(false);
    expect(view.emitted('denied')).toBeUndefined();
    await view.get('[data-testid="role-show-members"]').trigger('click');
    expect(view.emitted('members')).toHaveLength(1);
    view.unmount();
  },
);

it('没有可见的核准账套时不得声称业务权限为空', async () => {
  service.ReadTemplate.mockReset().mockResolvedValueOnce({
    ...source,
    current: [],
    catalogs: [],
  });
  const view = mount(RoleWorkspace, {
    props: { row, writable: false },
    global,
  });
  await flushPromises();
  expect(view.text()).toContain('emptyCatalog');
  expect(view.text()).not.toContain('emptyRules');
  view.unmount();
});

// 外部 Select 脱离当前抽屉时不能拦截本层取消。
it('角色首焦点和其他实例的弹层互不干扰', async () => {
  const other = document.createElement('div');
  other.className = 'ant-select-dropdown';
  document.body.append(other);
  const view = mount(RoleWorkspace, {
    attachTo: document.body,
    global,
    props: { writable: true },
  });
  await flushPromises();
  expect(view.element.contains(document.activeElement)).toBe(true);
  await view.get('[data-testid="role-cancel"]').trigger('click');
  expect(view.emitted('close')).toHaveLength(1);
  view.unmount();
  other.remove();
});
