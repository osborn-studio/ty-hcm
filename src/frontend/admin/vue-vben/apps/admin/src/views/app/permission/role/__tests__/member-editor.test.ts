// 角色页挂载实际用户办理表单，只有经确认的业务变更才能发送。
import type { Row } from '../../../directory/model';

import { flushPromises, mount } from '@vue/test-utils';
import { Checkbox } from 'ant-design-vue';
import { beforeEach, expect, it, vi } from 'vitest';

import RoleMembers from '../role-members.vue';

const api = vi.hoisted(() => ({
  readHcmAllocations: vi.fn(),
  ReadEditor: vi.fn(),
  PreviewEditor: vi.fn(),
  ApplyEditor: vi.fn(),
  listDirectory: vi.fn(),
  saveDirectory: vi.fn(),
  logout: vi.fn(),
}));
vi.mock('#/api/composables/directory', () => api);
vi.mock('#/api/composables/hcm-allocations', () => api);
vi.mock('#/api/client', () => ({ hcmApiClient: { enterpriseUsers: api } }));
vi.mock('#/stores/password', () => ({ encryptPassword: vi.fn() }));
vi.mock('#/stores/authentication.store', () => ({ useAuthStore: () => api }));
vi.mock('#/api/composables/hcm-accounts', () => ({
  listHcmAccountPeople: vi.fn(),
}));
vi.mock('@vben/locales', () => ({
  useI18n: () => ({ t: (key: string) => key }),
  $t: (key: string) => key,
}));

const accessCodes = [
  'hcm:books:enabled',
  'hcm:account:manage',
  'directory:user:read',
  'directory:user:write',
  'directory:role:read',
  'directory:role:write',
];
vi.mock('@vben/stores', () => ({ useAccessStore: () => ({ accessCodes }) }));
const access = { actor: 3, readable: true, writable: true };
const admin: Row = {
  id: 7,
  code: 'platform:admin',
  name: '系统管理员',
  status: 'ON',
  version: '29',
  protected: true,
  memberIds: [5],
};
const member: Row = {
  id: 5,
  username: 'lead',
  realname: '李四',
  status: 'NORMAL',
  version: '73',
  roleIds: [7],
  protected: true,
};
const snapshot = {
  account: { ...member, personKey: 'EMP', version: '3' },
  context: { bookId: '1', timeZone: 'Asia/Shanghai', evaluatedAt: '' },
  guardVersion: '9',
  administrator: {
    guardVersion: '9',
    userId: 5,
    personKey: 'EMP',
    bookName: '甲',
    actions: ['HANDOVER', 'REMOVE'],
  },
};
// 只替换抽屉的传送容器，使用原有成员列表、办理表单与确认控件。
async function open(role = admin, row = member) {
  api.listDirectory.mockImplementation(async (kind: string) => ({
    items: kind === 'user' ? [row] : [role],
  }));
  const view = mount(RoleMembers, {
    props: { role, access },
    global: {
      stubs: {
        ADrawer: {
          emits: ['close'],
          name: 'ADrawer',
          template: '<div><slot /><slot name="footer" /></div>',
        },
      },
    },
  });
  await flushPromises();
  return view;
}

beforeEach(() => {
  vi.resetAllMocks();
  api.ReadEditor.mockResolvedValue(snapshot);
});

const custom = { ...admin, code: 'store', protected: false, name: '店长' };
const staff = { ...member, protected: false };

it('管理员只读勾选用于核对成员，增设原始账号时仅提交核准期限，取消不写入', async () => {
  const until = '2099-01-01T00:00:00.000Z';
  api.ReadEditor.mockResolvedValue({
    ...snapshot,
    administrator: {
      ...snapshot.administrator,
      actions: ['ADD'],
      ceilingUntil: until,
    },
  });
  api.PreviewEditor.mockResolvedValue({
    guardVersion: '9',
    administrator: { action: 'ADD', bookName: '甲', personKey: 'EMP' },
  });
  const view = await open(
    { ...admin, memberIds: [] },
    { ...staff, roleIds: [] },
  );
  expect(view.text()).toContain('adminHint');
  await view.get('[data-testid="member-business-5"]').trigger('click');
  await flushPromises();
  expect(view.find('[data-testid="user-scopes"]').exists()).toBe(false);
  expect(view.find('[data-admin="REMOVE"]').exists()).toBe(false);
  view.getComponent(Checkbox).vm.$emit('change');
  await flushPromises();
  await view.get('[data-testid="user-reason"]').setValue('增设系统管理员');
  await view.get('[data-testid="member-preview"]').trigger('click');
  await flushPromises();
  expect(api.PreviewEditor).toHaveBeenCalledWith(
    expect.objectContaining({
      administrator: expect.objectContaining({
        action: 'ADD',
        userId: 5,
        until,
      }),
      directory: expect.objectContaining({ updateMask: [] }),
    }),
  );
  await view.get('[data-testid="cancel"]').trigger('click');
  expect(api.ApplyEditor).not.toHaveBeenCalled();
  expect(api.saveDirectory).not.toHaveBeenCalled();
  expect(view.find('[data-testid="member-editor"]').exists()).toBe(false);
  view.unmount();
});

// 撤回保留原段，新增保留拟授段，合法零侧省略数组。
function memberImpact(revoke: boolean) {
  const until = '2098-01-01T02:00:00Z';
  const line = {
    itemId: 'read',
    objectId: 'one',
    until,
    dateFrom: '2097-12-30',
    dateTo: '2098-01-01',
    immediate: !revoke,
    from: revoke ? '2097-12-30T00:00:00Z' : '',
  };
  return {
    roleName: '店长',
    members: '1',
    rules: '0',
    tasks: '0',
    until: revoke ? '' : until,
    review: {
      roleId: 7,
      sourceVersion: 'role-source',
      context: snapshot.context,
      action: revoke ? 'REVOKE' : 'ASSIGN',
      beforeCount: revoke ? 1 : 0,
      beforeRows: revoke ? [line] : undefined,
      afterCount: revoke ? 0 : 1,
      afterRows: revoke ? undefined : [line],
    },
  };
}

// 同一角色的分配和撤回必须使用目标账号的授权版本，不能修改其他角色。
function bookChange(assigned: boolean) {
  const assignments = assigned
    ? [{ roleId: 7 }, { roleId: 8 }]
    : [{ roleId: 8 }];
  api.ReadEditor.mockResolvedValue({ ...snapshot, assignments });
  api.readHcmAllocations.mockResolvedValue({
    context: snapshot.context,
    userId: 5,
    roleId: 7,
    assigned,
    guardVersion: '9',
    sourceVersion: 'role-source',
    items: [
      {
        id: 'read',
        name: '排班查看',
        until: '2099-05-01T00:00:00Z',
        usable: true,
        limit: ['one'],
        objects: [{ id: 'one', name: '一店' }],
      },
    ],
  });
  api.PreviewEditor.mockResolvedValue({
    guardVersion: '9',
    // 交接前的旧夹具缺少成员变更所必需的同源核对行。
    allocations: [memberImpact(assigned)],
  });
  api.ApplyEditor.mockResolvedValue({ id: 5, version: '74' });
}

// 将预览和确认分开核对，原目录只在成功后重新读取。
async function manageScope(action: 'ASSIGN' | 'REVOKE') {
  const assign = action === 'ASSIGN';
  bookChange(!assign);
  const view = await open(
    { ...custom, memberIds: assign ? [] : [5] },
    { ...staff, roleIds: assign ? [8] : [7, 8] },
  );
  await view.get('[data-testid="member-business-5"]').trigger('click');
  await flushPromises();
  expect(view.find('[data-admin]').exists()).toBe(false);
  expect(view.find('[data-identity]').exists()).toBe(false);
  expect(view.find('[data-testid="user-scope-add"]').exists()).toBe(false);
  await (assign
    ? view
        .get('input[data-object="one"],[data-object="one"] input')
        .setValue(true)
    : view.get('[data-testid="scope-revoke"]').trigger('click'));
  await flushPromises();
  expect(api.readHcmAllocations).toHaveBeenCalledTimes(1);
  expect(api.readHcmAllocations).toHaveBeenCalledWith({ userId: 5, roleId: 7 });
  if (assign)
    await view
      .get('[data-testid="user-scope-until"]')
      .setValue('2098-01-01T10:00');
  await view.get('[data-testid="user-reason"]').setValue('调整店长职责');
  await view.get('[data-testid="member-preview"]').trigger('click');
  await flushPromises();
  return view;
}

it.each(['ASSIGN', 'REVOKE'] as const)(
  '成员页办理 %s 只提交所选角色并回读双方',
  async (action) => {
    const view = await manageScope(action);
    const assign = action === 'ASSIGN';
    expect(api.PreviewEditor).toHaveBeenCalledWith(
      expect.objectContaining({
        accountVersion: '3',
        guardVersion: '9',
        allocations: [
          expect.objectContaining({
            action,
            roleId: 7,
            userId: 5,
            sourceVersion: 'role-source',
          }),
        ],
        directory: expect.objectContaining({
          id: 5,
          expectedVersion: '73',
          updateMask: [],
        }),
      }),
    );
    expect(api.ApplyEditor).not.toHaveBeenCalled();
    api.listDirectory.mockImplementation(async (kind: string) => ({
      items:
        kind === 'user'
          ? [{ ...staff, roleIds: assign ? [8, 7] : [8] }]
          : [{ ...custom, memberIds: assign ? [5] : [] }],
    }));
    await view.get('[data-testid="user-confirm"]').trigger('click');
    await flushPromises();
    expect(api.ApplyEditor).toHaveBeenCalledTimes(1);
    expect(api.saveDirectory).not.toHaveBeenCalled();
    expect(view.getComponent(Checkbox).props('checked')).toBe(assign);
    expect(view.emitted('saved')).toHaveLength(1);
    view.unmount();
  },
);

it('通用勾选提交时遇到服务端受控关系冲突，保留原关系并引导业务办理', async () => {
  api.saveDirectory.mockRejectedValue({
    code: 409,
    reason: 'DIRECTORY_IN_USE',
  });
  const view = await open(custom, staff);
  view.getComponent(Checkbox).vm.$emit('change');
  await flushPromises();
  await view.get('[data-testid="member-save"]').trigger('click');
  await flushPromises();
  expect(api.saveDirectory).toHaveBeenCalledTimes(1);
  expect(view.getComponent(Checkbox).props('checked')).toBe(true);
  expect(view.find('[data-testid="member-review"]').exists()).toBe(false);
  expect(view.find('[data-testid="member-projection"]').exists()).toBe(true);
  expect(view.find('[data-testid="member-business-5"]').exists()).toBe(true);
  view.unmount();
});

it('管理员角色始终禁止通用勾选，不能依赖可能陈旧的保护标记', async () => {
  const view = await open({ ...admin, protected: false }, staff);
  expect(view.getComponent(Checkbox).props('disabled')).toBe(true);
  expect(view.find('[data-testid="member-save"]').exists()).toBe(false);
  expect(view.find('[data-testid="member-business-5"]').exists()).toBe(true);
  view.unmount();
});

it('原有通用关系仍可勾选并双向回读，其他角色分配不受影响', async () => {
  api.ReadEditor.mockResolvedValue({
    ...snapshot,
    assignments: [{ roleId: 8 }],
  });
  const view = await open(
    { ...custom, memberIds: [] },
    { ...staff, roleIds: [8] },
  );
  view.getComponent(Checkbox).vm.$emit('change');
  await flushPromises();
  api.listDirectory.mockImplementation(async (kind: string) => ({
    items: kind === 'user' ? [{ ...staff, roleIds: [8, 7] }] : [custom],
  }));
  await view.get('[data-testid="member-save"]').trigger('click');
  await flushPromises();
  expect(api.saveDirectory).toHaveBeenCalledWith(
    'user',
    expect.objectContaining({
      expectedVersion: '73',
      updateMask: ['roleIds'],
      data: { roleIds: [8, 7] },
    }),
  );
  expect(view.getComponent(Checkbox).props('checked')).toBe(true);
  expect(view.emitted('saved')).toHaveLength(1);
  view.unmount();
});

it('本人、停用或只读场景不发出敏感读取，打开后失权立即释放表单', async () => {
  const view = await open();
  await view.get('[data-testid="member-business-5"]').trigger('click');
  await flushPromises();
  await view.setProps({ access: { ...access, writable: false } });
  await flushPromises();
  expect(view.find('[data-testid="user-business"]').exists()).toBe(false);
  expect(view.emitted('denied')).toHaveLength(1);
  view.unmount();
  const self = await open({ ...admin, memberIds: [3] }, { ...member, id: 3 });
  expect(self.find('[data-testid="member-business-3"]').exists()).toBe(false);
  self.unmount();
  const inactive = await open(admin, { ...member, status: 'DISABLED' });
  expect(inactive.find('[data-testid="member-business-5"]').exists()).toBe(
    false,
  );
  inactive.unmount();
  expect(api.ReadEditor).toHaveBeenCalledTimes(1);
});

it('预约分配的成员取消通用勾选会引导至账套办理，不发起写请求', async () => {
  api.ReadEditor.mockResolvedValue({
    ...snapshot,
    assignments: [{ roleId: 7, from: '2099-12-01T00:00:00Z' }],
  });
  const view = await open(custom, staff);
  expect(api.ReadEditor).not.toHaveBeenCalled();
  view.getComponent(Checkbox).vm.$emit('change');
  await flushPromises();
  expect(view.getComponent(Checkbox).props('checked')).toBe(true);
  expect(view.find('[data-testid="member-review"]').exists()).toBe(false);
  expect(view.get('[data-testid="member-projection"]').text()).toContain(
    'managed',
  );
  await view.get('[data-testid="member-business-5"]').trigger('click');
  await flushPromises();
  expect(view.find('[data-testid="member-editor"]').exists()).toBe(true);
  expect(api.saveDirectory).not.toHaveBeenCalled();
  expect(api.ApplyEditor).not.toHaveBeenCalled();
  view.unmount();
});

it('成员办理表单独立滚动，原因与固定操作区同时保持可达', async () => {
  const view = await open();
  await view.get('[data-testid="member-business-5"]').trigger('click');
  await flushPromises();
  await view.get('[data-admin="HANDOVER"]').trigger('click');
  const content = view.get('[data-testid="member-form-scroll"]');
  expect(content.classes()).toContain('overflow-y-auto');
  expect(view.get('[data-testid=member-editor]').classes()).toContain(
    'flex-col',
  );
  expect(content.classes()).toContain('flex-1');
  expect(content.find('[data-testid="user-reason"]').exists()).toBe(true);
  expect(view.get('[data-testid="member-actions"]').classes()).toContain(
    'shrink-0',
  );
  view.unmount();
});

it('受保护管理员从成员入口预览并确认交接，不写通用角色，立即交接释放原会话', async () => {
  api.PreviewEditor.mockResolvedValue({
    guardVersion: '9',
    administrator: { action: 'HANDOVER', bookName: '甲', personKey: 'EMP' },
  });
  api.ApplyEditor.mockResolvedValue({ id: 5, version: '74' });
  const view = await open();
  await view.get('[data-testid="member-business-5"]').trigger('click');
  await flushPromises();
  expect(api.ReadEditor).toHaveBeenCalledWith({ userId: 5 });
  await view.get('[data-admin="HANDOVER"]').trigger('click');
  await view.get('[data-testid="user-reason"]').setValue('已核对接任范围');
  await view.get('[data-testid="member-preview"]').trigger('click');
  await flushPromises();
  expect(api.PreviewEditor).toHaveBeenCalledWith(
    expect.objectContaining({
      administrator: expect.objectContaining({ action: 'HANDOVER', userId: 5 }),
      directory: expect.objectContaining({
        id: 5,
        expectedVersion: '73',
        updateMask: [],
      }),
    }),
  );
  expect(api.ApplyEditor).not.toHaveBeenCalled();
  await view.get('[data-testid="user-confirm"]').trigger('click');
  await flushPromises();
  expect(api.ApplyEditor).toHaveBeenCalledTimes(1);
  expect(api.saveDirectory).not.toHaveBeenCalled();
  expect(api.logout).toHaveBeenCalledWith(false);
  view.unmount();
});

// 打开管理员交接并填好原因，还没有提交。
async function draft() {
  const view = await open();
  await view.get('[data-testid="member-business-5"]').trigger('click');
  await flushPromises();
  await view.get('[data-admin="HANDOVER"]').trigger('click');
  await view.get('[data-testid="user-reason"]').setValue('已核对接任范围');
  return view;
}
const reason = '[data-testid="user-reason"]';

// 是否正在问要不要放弃。
function asking(view: Awaited<ReturnType<typeof open>>) {
  return view.find('[data-testid="drawer-discard"]').exists();
}

it.each(['返回', '关闭'])(
  '填了内容后%s先询问，继续编辑不丢内容',
  async (way) => {
    const view = await draft();
    // 抽屉右上角关闭和页脚返回都会清掉表单。
    const go = async () => {
      if (way === '返回')
        await view.get('[data-testid="member-back"]').trigger('click');
      else view.getComponent({ name: 'ADrawer' }).vm.$emit('close');
      await flushPromises();
    };
    await go();
    expect(asking(view)).toBe(true);
    expect(view.emitted('close')).toBeUndefined();
    await view.get('[data-testid="drawer-continue"]').trigger('click');
    expect(asking(view)).toBe(false);
    expect(view.get<HTMLTextAreaElement>(reason).element.value).toBe(
      '已核对接任范围',
    );
    await go();
    await view.get('[data-testid="drawer-discard-confirm"]').trigger('click');
    await flushPromises();
    expect(asking(view)).toBe(false);
    // 返回只离开表单，关闭由外层收起整个抽屉。
    if (way === '返回') {
      expect(view.find('[data-testid="member-editor"]').exists()).toBe(false);
      expect(view.emitted('close')).toBeUndefined();
    } else expect(view.emitted('close')).toHaveLength(1);
    expect(api.PreviewEditor).not.toHaveBeenCalled();
    view.unmount();
  },
);

// 已有分配的成员点「调整范围」，表单按现有内容回填，还没有改。
async function adjusting() {
  bookChange(true);
  const ready = await api.readHcmAllocations();
  api.readHcmAllocations.mockResolvedValue({
    ...ready,
    until: '2098-01-01T02:00:00Z',
    items: [{ ...ready.items[0], selected: ['one'] }],
  });
  const view = await open(
    { ...custom, memberIds: [5] },
    { ...staff, roleIds: [7, 8] },
  );
  await view.get('[data-testid="member-business-5"]').trigger('click');
  await flushPromises();
  await view.get('[data-testid="scope-edit"]').trigger('click');
  await flushPromises();
  return view;
}

it('点了调整范围但没有改，返回和关闭都不询问', async () => {
  const view = await adjusting();
  await view.get('[data-testid="member-back"]').trigger('click');
  expect(asking(view)).toBe(false);
  expect(view.find('[data-testid="member-editor"]').exists()).toBe(false);
  await view.get('[data-testid="member-business-5"]').trigger('click');
  await flushPromises();
  await view.get('[data-testid="scope-edit"]').trigger('click');
  await flushPromises();
  view.getComponent({ name: 'ADrawer' }).vm.$emit('close');
  await flushPromises();
  expect(asking(view)).toBe(false);
  expect(view.emitted('close')).toHaveLength(1);
  view.unmount();
});

const until = '[data-testid="user-scope-until"]';
// 现有截止是 2098-01-01 10:00:00（上海时间）。
it.each([
  ['截止', until, '2098-01-01T09:00'],
  ['开始', '[data-testid="user-scope-from"]', '2097-01-01T10:00'],
  ['业务开始日', 'input[aria-label="hcm.scope.dateFrom"]', '2097-12-30'],
  ['业务结束日', 'input[aria-label="hcm.scope.dateTo"]', '2097-12-31'],
  ['原因', reason, '调整'],
  ['范围', 'input[data-object="one"],[data-object="one"] input', false],
])('调整范围时改了%s，返回照样询问', async (_, field, value) => {
  const view = await adjusting();
  await view.get(field).setValue(value);
  await view.get('[data-testid="member-back"]').trigger('click');
  expect(asking(view)).toBe(true);
  expect(view.find('[data-testid="member-editor"]').exists()).toBe(true);
  view.unmount();
});

it('改完又改回原样，返回不询问', async () => {
  const view = await adjusting();
  // 浏览器会省掉为零的秒，时刻没有变。
  await view.get(until).setValue('2098-01-01T09:00');
  await view.get(until).setValue('2098-01-01T10:00');
  await view.get('[data-testid="member-back"]').trigger('click');
  expect(asking(view)).toBe(false);
  expect(view.find('[data-testid="member-editor"]').exists()).toBe(false);
  view.unmount();
});

it('点了撤回，还没写原因，返回也要询问', async () => {
  bookChange(true);
  const view = await open(
    { ...custom, memberIds: [5] },
    { ...staff, roleIds: [7, 8] },
  );
  await view.get('[data-testid="member-business-5"]').trigger('click');
  await flushPromises();
  await view.get('[data-testid="scope-revoke"]').trigger('click');
  await flushPromises();
  await view.get('[data-testid="member-back"]').trigger('click');
  expect(asking(view)).toBe(true);
  view.unmount();
});

// 首次分配时表单自动打开，不是本人填的。勾了范围才算更改。
it.each([false, true])('首次分配，勾过范围：%s', async (picked) => {
  bookChange(false);
  const view = await open(
    { ...custom, memberIds: [] },
    { ...staff, roleIds: [8] },
  );
  await view.get('[data-testid="member-business-5"]').trigger('click');
  await flushPromises();
  expect(view.findAll(until)).toHaveLength(1);
  if (picked)
    await view
      .get('input[data-object="one"],[data-object="one"] input')
      .setValue(true);
  await view.get('[data-testid="member-back"]').trigger('click');
  expect(asking(view)).toBe(picked);
  view.unmount();
});

it('没有填写时返回和关闭都不询问', async () => {
  const view = await open();
  await view.get('[data-testid="member-business-5"]').trigger('click');
  await flushPromises();
  await view.get('[data-testid="member-back"]').trigger('click');
  expect(view.find('[data-testid="member-editor"]').exists()).toBe(false);
  view.getComponent({ name: 'ADrawer' }).vm.$emit('close');
  expect(view.emitted('close')).toHaveLength(1);
  view.unmount();
});
