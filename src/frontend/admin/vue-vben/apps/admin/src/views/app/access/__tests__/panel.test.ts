// 原用户详情内权限预览、办理及只读模拟不得互相带入身份和表单数据。
import { flushPromises, mount } from '@vue/test-utils';
import { Select } from 'ant-design-vue';
import { beforeEach, expect, it, vi } from 'vitest';

import AccessDrawer from '../access-drawer.vue';

const api = vi.hoisted(() => ({
  ReadAccess: vi.fn(),
  ApplyDirect: vi.fn(),
  PreviewDirect: vi.fn(),
  Simulate: vi.fn(),
  UseAccess: vi.fn(),
}));
vi.mock('#/api/client', () => ({ hcmApiClient: { enterpriseAccess: api } }));
vi.mock('@vben/locales', () => ({
  useI18n: () => ({ t: (key: string) => key }),
}));

const row = { id: 12, status: 'NORMAL', realname: '李店长' };
const until = '2099-12-31T10:00:00Z';
// 角色来源和当前账套个人来源并存，审批案例的实际正文不得出现在模拟区。
const item = {
  id: 'view',
  name: '查考勤',
  resource: '考勤',
  action: '查看',
  objects: [{ id: 'A', name: '甲店' }],
};
const direct = {
  id: '83',
  version: '2',
  status: 'ACTIVE',
  effect: 'ALLOW',
  reason: '原有授权',
  itemName: '查考勤',
  objectName: '甲店',
  until,
};
const origin = {
  source: 'ROLE',
  sourceId: '4',
  label: '门店店长',
  itemId: 'view',
  objectId: 'A',
  until,
};
const panel = {
  userId: 12,
  bookId: '6',
  guardVersion: '77',
  revision: 'g77',
  timeZone: 'Asia/Shanghai',
  catalog: { bookId: '6', items: [item] },
  current: [origin],
  direct: [direct],
  cases: [
    {
      id: 'safe',
      itemId: 'view',
      objectId: 'A',
      title: '甲店排班核对',
      day: '2026-09-01',
      state: '待审',
    },
  ],
};
const impact = {
  action: 'DENY',
  itemName: '查考勤',
  objectName: '甲店',
  from: '2026-01-01T00:00:00Z',
  until,
  effect: 'DENY',
  tasks: '23',
  affected: '1',
};
beforeEach(() => {
  vi.resetAllMocks();
  api.ReadAccess.mockResolvedValue(panel);
  api.PreviewDirect.mockResolvedValue(impact);
  api.ApplyDirect.mockResolvedValue({ id: '89', version: '1' });
  api.Simulate.mockResolvedValue({
    allowed: true,
    reason: 'ALLOWED',
    origin,
    at: '2026-09-01T00:00:00Z',
    auditId: 'audit-31',
    text: '禁止泄漏正文',
  });
});

// 在真实抽屉主体触发控件，仅替换传送容器。
async function drawer(actor = 8) {
  const view = mount(AccessDrawer, {
    props: { row, actor },
    global: { stubs: { ADrawer: { template: '<div><slot /></div>' } } },
  });
  await flushPromises();
  return view;
}
// 选择器按核准 ID 触发，不能按可见标签构造权限。
async function pick(
  view: Awaited<ReturnType<typeof drawer>>,
  id: string,
  value: string,
) {
  view
    .get(`[data-testid="${id}"]`)
    .getComponent(Select)
    .vm.$emit('update:value', value);
  await view.vm.$nextTick();
}
async function preview() {
  const view = await drawer();
  await pick(view, 'direct-action', 'DENY');
  await pick(view, 'direct-item', 'view');
  await pick(view, 'direct-object', 'A');
  await view.get('[data-testid="direct-until"]').setValue('2099-12-01T00:00');
  await view.get('[data-testid="direct-date-from"]').setValue('2026-09-01');
  await view.get('[data-testid="direct-date-to"]').setValue('2026-09-30');
  await view.get('[data-testid="direct-reason"]').setValue(' 临时限制 ');
  await view.get('[data-testid="direct-preview"]').trigger('click');
  await flushPromises();
  return view;
}

it('允许及拒绝均需看到影响再确认，确认使用原文并重新读权限', async () => {
  const view = await preview();
  expect(view.get('[data-testid="access-current"]').text()).toContain(
    '门店店长',
  );
  expect(view.text()).toContain('原有授权');
  expect(view.get('[data-testid="direct-impact"]').text()).toContain('23');
  expect(api.ApplyDirect).not.toHaveBeenCalled();
  expect(api.PreviewDirect).toHaveBeenCalledWith(
    expect.objectContaining({
      action: 'DENY',
      reason: '临时限制',
      itemId: 'view',
      objectId: 'A',
      guardVersion: '77',
    }),
  );
  await view.get('[data-testid="direct-confirm"]').trigger('click');
  await flushPromises();
  expect(api.ApplyDirect).toHaveBeenCalledWith(
    api.PreviewDirect.mock.calls[0]?.[0],
  );
  expect(api.ReadAccess).toHaveBeenCalledTimes(2);
  expect(api.Simulate).not.toHaveBeenCalled();
  view.unmount();
});
it('只撤销点选的记录并登记独立原因，取消预览不生效', async () => {
  const view = await drawer();
  api.PreviewDirect.mockResolvedValue({
    ...impact,
    action: 'REVOKE',
    effect: 'ALLOW',
  });
  await view.get('[data-testid="direct-revoke"]').trigger('click');
  await view.get('[data-testid="direct-reason"]').setValue('完成交接');
  await view.get('[data-testid="direct-preview"]').trigger('click');
  await flushPromises();
  expect(api.PreviewDirect).toHaveBeenCalledWith(
    expect.objectContaining({
      action: 'REVOKE',
      recordId: '83',
      recordVersion: '2',
      reason: '完成交接',
    }),
  );
  await view.get('[data-testid="direct-back"]').trigger('click');
  expect(api.ApplyDirect).not.toHaveBeenCalled();
  view.unmount();
});
it('模拟只有账号、选定案例和核验时刻，展示来源与审计编号，不使用真实访问', async () => {
  const view = await drawer();
  await pick(view, 'simulation-case', 'safe');
  await view.get('[data-testid="simulation-run"]').trigger('click');
  await flushPromises();
  expect(api.Simulate).toHaveBeenCalledWith({
    userId: 12,
    caseId: 'safe',
    at: undefined,
  });
  const result = view.get('[data-testid="simulation-result"]').text();
  for (const part of ['ALLOWED', '门店店长', 'audit-31'])
    expect(result).toContain(part);
  expect(view.text()).not.toContain('禁止泄漏正文');
  expect(api.UseAccess).not.toHaveBeenCalled();
  expect(api.PreviewDirect).not.toHaveBeenCalled();
  await view.get('[data-testid="simulation-at"]').setValue('2099-01-01T10:00');
  expect(view.find('[data-testid="simulation-result"]').exists()).toBe(false);
  view.unmount();
});
it('本人可核查但不显示本人授权新增或撤销入口', async () => {
  const view = await drawer(12);
  expect(view.find('[data-testid="direct-preview"]').exists()).toBe(false);
  expect(view.find('[data-testid="direct-revoke"]').exists()).toBe(false);
  view.unmount();
});
it('失权后清空原记录、预览和模拟，不直接展示服务端错误正文', async () => {
  const view = await preview();
  api.ApplyDirect.mockRejectedValue({ code: 403, message: '不应回显' });
  await view.get('[data-testid="direct-confirm"]').trigger('click');
  await flushPromises();
  expect(view.text()).not.toContain('原有授权');
  expect(view.text()).not.toContain('不应回显');
  expect(view.find('[data-testid="direct-confirm"]').exists()).toBe(false);
  view.unmount();
});
it('过期预览须刷新，严禁继续提交或偷换授权版本', async () => {
  const view = await preview();
  api.ApplyDirect.mockRejectedValue({ code: 409 });
  await view.get('[data-testid="direct-confirm"]').trigger('click');
  await flushPromises();
  expect(view.find('[data-testid="direct-confirm"]').exists()).toBe(false);
  expect(view.text()).toContain('stale');
  view.unmount();
});

it('个人详情按授权名称及本地化时区展示，不出现人员编号和裸时区', async () => {
  const view = await drawer();
  expect(view.text()).toContain('李店长');
  expect(view.text()).not.toMatch(/Asia\/Shanghai|#12\b|#6\b/u);
  expect(view.text()).toContain('北京时间');
  view.unmount();
});
