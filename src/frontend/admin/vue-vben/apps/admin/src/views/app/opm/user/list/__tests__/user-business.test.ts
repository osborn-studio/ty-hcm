// 身份与管理员办理在用户抽屉内完成，影响预览和确认复用同一次冻结请求。
import { flushPromises, mount } from '@vue/test-utils';
import { Select } from 'ant-design-vue';
import { beforeEach, expect, it, vi } from 'vitest';

import { bookUserChange } from '../../../../directory/model';
import UserBusiness from '../user-business.vue';

const api = vi.hoisted(() => ({
  GetAllocation: vi.fn(),
  ReadEditor: vi.fn(),
  PreviewEditor: vi.fn(),
  ApplyEditor: vi.fn(),
}));
const encrypt = vi.hoisted(() => vi.fn(() => 'cipher'));
vi.mock('#/api/composables/hcm-allocations', () => ({
  readHcmAllocations: (args: unknown) => api.GetAllocation(args),
}));
vi.mock('#/api/client', () => ({ hcmApiClient: { enterpriseUsers: api } }));
vi.mock('#/stores/password', () => ({ encryptPassword: encrypt }));
vi.mock('#/api/composables/hcm-accounts', () => ({
  listHcmAccountPeople: async () => ({
    items: [{ name: '核准员工', personKey: 'EMP' }],
    total: '1',
  }),
}));
vi.mock('@vben/locales', () => ({
  useI18n: () => ({ t: (key: string) => key }),
  $t: (key: string) => key,
}));

const row = {
  id: 5,
  version: '73',
  username: 'lead',
  status: 'NORMAL',
  realname: '李四',
};
const snapshot = {
  account: { ...row, personKey: 'EMP', version: '3' },
  guardVersion: '9',
  bindings: [{ personKey: 'EMP', boundAt: '2026-01-01T00:00:00Z' }],
  administrator: {
    guardVersion: '9',
    userId: 5,
    personKey: 'EMP',
    bookName: '甲',
    actions: ['HANDOVER', 'REMOVE'],
  },
};
const props = { row, roles: [], canAssign: false };

it('反向入口只显示目标业务角色，可预览当前账号的指定分配', async () => {
  const role = { id: 13, code: 'hcm:hr', status: 'ON', name: 'HR 专员' };
  api.ReadEditor.mockResolvedValue(snapshot);
  api.GetAllocation.mockResolvedValue({
    roleId: 13,
    userId: 5,
    guardVersion: '9',
    sourceVersion: 'b',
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
    allocations: [
      { roleName: 'HR 专员', members: '1', rules: '0', tasks: '0' },
    ],
  });
  const view = mount(UserBusiness, {
    props: { ...props, canAssign: true, focusRole: role, roles: [role] },
  });
  await flushPromises();
  expect(view.find('[data-admin]').exists()).toBe(false);
  expect(view.find('[data-identity]').exists()).toBe(false);
  expect(view.find('[data-testid="user-scope-add"]').exists()).toBe(false);
  expect(api.GetAllocation).toHaveBeenCalledTimes(1);
  await view
    .get('input[data-object="one"],[data-object="one"] input')
    .setValue(true);
  await flushPromises();
  expect(api.GetAllocation).toHaveBeenCalledWith({ roleId: 13, userId: 5 });
  await view
    .get('[data-testid="user-scope-until"]')
    .setValue('2098-01-01T10:00');
  await view.get('[data-testid="user-reason"]').setValue('排班');
  await view.vm.prepare();
  expect(api.PreviewEditor).toHaveBeenCalledWith(
    expect.objectContaining({
      allocations: [
        expect.objectContaining({
          roleId: 13,
          userId: 5,
          action: 'ASSIGN',
          choices: [
            expect.objectContaining({ itemId: 'read', objectIds: ['one'] }),
          ],
        }),
      ],
    }),
  );
  view.unmount();
});
beforeEach(() => {
  vi.clearAllMocks();
});

it('管理员交接须由允许的动作发起，取消不发送确认', async () => {
  api.ReadEditor.mockResolvedValue(snapshot);
  api.PreviewEditor.mockResolvedValue({
    guardVersion: '9',
    administrator: { action: 'HANDOVER', bookName: '甲', personKey: 'EMP' },
  });
  const view = mount(UserBusiness, { props });
  await flushPromises();
  expect(view.text()).toContain('EMP');
  expect(view.find('[data-admin="ADD"]').exists()).toBe(false);
  expect(view.find('[data-admin="REMOVE"]').exists()).toBe(true);
  await view.get('[data-admin="HANDOVER"]').trigger('click');
  await view.get('[data-testid="user-reason"]').setValue('交接');
  await view.vm.prepare();
  expect(api.PreviewEditor).toHaveBeenCalledWith(
    expect.objectContaining({
      administrator: expect.objectContaining({ action: 'HANDOVER', userId: 5 }),
    }),
  );
  await view.get('[data-testid="user-back"]').trigger('click');
  expect(api.ApplyEditor).not.toHaveBeenCalled();
  view.unmount();
});

it('新建并关联只加密一次，确认前不写入，失败重试仍使用原密文', async () => {
  api.ReadEditor.mockResolvedValue({ guardVersion: '8' });
  api.PreviewEditor.mockResolvedValue({
    guardVersion: '8',
    identity: {
      action: 'BIND',
      assignments: '0',
      delegations: '0',
      nextPerson: 'EMP',
    },
  });
  api.ApplyEditor.mockRejectedValueOnce(new Error('network')).mockResolvedValue(
    { id: 9, version: '783' },
  );
  const view = mount(UserBusiness, { props: { ...props, row: {} } });
  await flushPromises();
  await view.get('[data-identity="BIND"]').trigger('click');
  await flushPromises();
  view
    .get('[data-testid="user-person"]')
    .getComponent(Select)
    .vm.$emit('update:value', 'EMP');
  await view.get('[data-testid="user-reason"]').setValue('入职');
  await view.vm.prepare(
    bookUserChange(
      {},
      {
        username: 'first',
        password: 'input',
        description: '同步备注',
        primaryPositionId: 7,
        positionIds: [7],
      },
      'new',
    ),
  );
  expect(view.get('[data-testid="user-differences"]').text()).toContain(
    '同步备注',
  );
  expect(view.text()).not.toContain('cipher');
  expect(view.text()).not.toContain('input');
  expect(api.PreviewEditor.mock.calls[0]?.[0].directory.data.password).toBe(
    'cipher',
  );
  expect(encrypt).toHaveBeenCalledOnce();
  expect(api.ApplyEditor).not.toHaveBeenCalled();
  for (let n = 0; n < 2; n++) {
    await view.get('[data-testid="user-confirm"]').trigger('click');
    await flushPromises();
    expect(api.ApplyEditor).toHaveBeenNthCalledWith(
      n + 1,
      api.PreviewEditor.mock.calls[0]?.[0],
    );
  }
  expect(encrypt).toHaveBeenCalledOnce();
  expect(view.emitted('saved')).toHaveLength(1);
  view.unmount();
});

it('失权关闭办理区，不回填身份和资格', async () => {
  api.ReadEditor.mockRejectedValue({ code: 403 });
  const view = mount(UserBusiness, { props });
  await flushPromises();
  expect(view.emitted('denied')).toHaveLength(1);
  expect(view.find('[data-admin]').exists()).toBe(false);
  view.unmount();
});

it.each([
  ['REMOVE', 'ADMIN_GAP', 'hcm.admin.gapError'],
  ['HANDOVER', 'ACCOUNT_LAST_ADMIN', 'hcm.account.lastAdmin'],
])('连续性校验 %s 失败明确提示且不确认', async (action, reason, label) => {
  api.ReadEditor.mockResolvedValue(snapshot);
  api.PreviewEditor.mockRejectedValueOnce({ code: 409, reason });
  const view = mount(UserBusiness, { props });
  await flushPromises();
  await view.get(`[data-admin="${action}"]`).trigger('click');
  await view.get('[data-testid="user-reason"]').setValue('权限调整');
  await view.vm.prepare();
  expect(view.get('[data-testid="user-issue"]').text()).toContain(label);
  expect(api.ApplyEditor).not.toHaveBeenCalled();
  view.unmount();
});
