// 原用户详情内权限预览、办理及只读模拟不得互相带入身份和表单数据。
import { flushPromises, mount } from '@vue/test-utils';
import { Select } from 'ant-design-vue';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { bookEpoch } from '#/stores/book-epoch';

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
  $t: (key: string) => key,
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
  // 即时起点省略，申请截止来自上海输入 2099-12-01 00:00。
  until: '2099-11-30T16:00:00Z',
  effect: 'DENY',
  tasks: '23',
  affected: '1',
};
// 真实选账代次与权限面板同账，选择结束后销毁测试会话。
beforeEach(() => {
  vi.resetAllMocks();
  bookEpoch.login();
  bookEpoch.begin();
  bookEpoch.finish('6');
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
afterEach(() => bookEpoch.logout());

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
    until,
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
it('新增授权时的按钮写“关闭权限详情”，只有撤销时才写“取消撤销”', async () => {
  const view = await drawer();
  // 没有选中记录时，这个按钮只关闭抽屉。
  const dismiss = 'osAccess.access.dismiss';
  expect(view.get('[data-testid="direct-dismiss"]').text()).toBe(dismiss);
  expect(view.find('[data-testid="direct-cancel"]').exists()).toBe(false);
  await view.get('[data-testid="direct-revoke"]').trigger('click');
  expect(view.get('[data-testid="direct-cancel"]').text()).toBe('cancel');
  expect(view.get('[data-testid="direct-dismiss"]').text()).toBe(dismiss);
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

// 账套时区不可核验时停止该抽屉的时间办理并明确提示。
it.each(['', 'Invalid/Nowhere'])(
  '直授缺少有效账套时区 %s',
  async (timeZone) => {
    api.ReadAccess.mockResolvedValue({ ...panel, timeZone });
    const view = await drawer();
    expect(view.text()).toContain('timeZone');
    expect(view.text()).not.toContain('2099');
    expect(api.PreviewDirect).not.toHaveBeenCalled();
    view.unmount();
  },
);

// 两个编号彼此一致，仍须与本次实际选账一致。
it('用户正确但面板与目录同时跨账时不展示或办理', async () => {
  api.ReadAccess.mockResolvedValue({
    ...panel,
    bookId: '9',
    catalog: { ...panel.catalog, bookId: '9' },
  });
  const view = await drawer();
  expect(view.find('[data-testid=access-current]').exists()).toBe(false);
  expect(view.find('[data-testid=direct-preview]').exists()).toBe(false);
  expect(api.PreviewDirect).not.toHaveBeenCalled();
  view.unmount();
});

// 预览响应不得替换原文、从即时变为预约或偷换允许与拒绝。
it.each([{ from: '2026-01-01T00:00:00Z' }, { until }, { effect: 'ALLOW' }])(
  '直授预览与原文矛盾阻止确认 %#',
  async (change) => {
    api.PreviewDirect.mockResolvedValue({ ...impact, ...change });
    const view = await preview();
    expect(view.find('[data-testid=direct-confirm]').exists()).toBe(false);
    expect(view.text()).toContain('blocked');
    expect(api.ApplyDirect).not.toHaveBeenCalled();
    view.unmount();
  },
);

// 同一瞬间采用不同的偏移格式可以正常提交。
it('等价时点预览允许确认', async () => {
  api.PreviewDirect.mockResolvedValue({
    ...impact,
    until: '2099-12-01T00:00:00+08:00',
  });
  const view = await preview();
  await view.get('[data-testid=direct-confirm]').trigger('click');
  expect(api.ApplyDirect).toHaveBeenCalledWith(
    api.PreviewDirect.mock.calls[0]?.[0],
  );
  view.unmount();
});

// 预约撤销须回显请求的撤销时刻，不能当成立即撤销。
it('预约撤销丢失起点不允许确认', async () => {
  api.PreviewDirect.mockResolvedValue({
    ...impact,
    action: 'REVOKE',
    effect: 'ALLOW',
    until,
  });
  const view = await drawer();
  await view.get('[data-testid=direct-revoke]').trigger('click');
  await view.get('[data-testid=direct-revoke-at]').setValue('2090-02-03T06:00');
  await view.get('[data-testid=direct-reason]').setValue('预约撤回');
  await view.get('[data-testid=direct-preview]').trigger('click');
  await flushPromises();
  expect(api.PreviewDirect).toHaveBeenCalledOnce();
  expect(view.find('[data-testid=direct-confirm]').exists()).toBe(false);
  expect(api.ApplyDirect).not.toHaveBeenCalled();
  view.unmount();
});

// 面板发出后完成一次同账切回，即使账套编号正确，旧回包也需清场。
it('同账新选择不接收迟到的核查响应', async () => {
  let finish!: () => void;
  api.ReadAccess.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = () => resolve(panel);
      }),
  );
  const view = await drawer();
  bookEpoch.begin();
  bookEpoch.finish('6');
  finish();
  await flushPromises();
  expect(view.find('[data-testid=access-current]').exists()).toBe(false);
  expect(view.find('[data-testid=direct-preview]').exists()).toBe(false);
  expect(api.PreviewDirect).not.toHaveBeenCalled();
  view.unmount();
});

// 同一核准事项内只有两个稳定键，工资组来自本次可见目录。
function sameNameCatalog(first: string, second: string) {
  const objects = [
    { id: 'A', name: '甲店', kind: 'STORE', group: first },
    { id: 'other-store', name: '甲店', kind: 'STORE', group: second },
  ];
  api.ReadAccess.mockResolvedValue({
    ...panel,
    catalog: { ...panel.catalog, items: [{ ...item, objects }] },
  });
}

it.each(['甲工资组', ''])(
  '个人直授同名不可辨候选均禁选，组别 %s',
  async (group) => {
    sameNameCatalog(group, group);
    const view = await drawer();
    await pick(view, 'direct-item', 'view');
    const options = view
      .get('[data-testid=direct-object]')
      .getComponent(Select)
      .props('options');
    expect(options).toMatchObject([
      { value: 'A', disabled: true },
      { value: 'other-store', disabled: true },
    ]);
    expect(JSON.stringify(options?.map((option) => option.label))).not.toMatch(
      /other-store|STORE/u,
    );
    view.unmount();
  },
);

// 模拟草稿回填直接触发选择事件，即使候选禁用也不得产生预览。
it('个人直授绕过禁选也不能预览同名同组对象', async () => {
  sameNameCatalog('甲工资组', '甲工资组');
  const view = await preview();
  expect(api.PreviewDirect).not.toHaveBeenCalled();
  expect(view.find('[data-testid=direct-confirm]').exists()).toBe(false);
  expect(api.ApplyDirect).not.toHaveBeenCalled();
  view.unmount();
});

it('个人直授同名可辨时预览仅显示所选组且提交原稳定键', async () => {
  sameNameCatalog('甲工资组', '乙工资组');
  const view = await preview();
  const summary = view.get('[data-testid=direct-impact]').text();
  expect(summary).toContain('甲工资组');
  expect(summary).not.toMatch(/乙工资组|other-store|STORE/u);
  await view.get('[data-testid=direct-confirm]').trigger('click');
  expect(api.ApplyDirect).toHaveBeenCalledWith(
    api.PreviewDirect.mock.calls[0]?.[0],
  );
  expect(api.ApplyDirect).toHaveBeenCalledWith(
    expect.objectContaining({ itemId: 'view', objectId: 'A' }),
  );
  view.unmount();
});

// 即使效果和时刻正确，也不能把另一事项或对象的影响当成当前申请。
it.each([{ itemName: '查工资' }, { objectName: '乙店' }])(
  '个人直授回包名称错配不得确认 %#',
  async (bad) => {
    api.PreviewDirect.mockResolvedValue({ ...impact, ...bad });
    const view = await preview();
    expect(api.PreviewDirect).toHaveBeenCalledOnce();
    expect(view.find('[data-testid=direct-confirm]').exists()).toBe(false);
    expect(view.text()).toContain('blocked');
    expect(api.ApplyDirect).not.toHaveBeenCalled();
    view.unmount();
  },
);
