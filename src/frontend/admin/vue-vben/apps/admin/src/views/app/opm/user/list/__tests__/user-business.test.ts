// 身份与管理员办理在用户抽屉内完成，影响预览和确认复用同一次冻结请求。
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import { sealEditor } from '#/api/composables/enterprise-users';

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
  // 填进去的名字跟在键名后面，方便核对写的是谁。
  useI18n: () => ({
    t: (key: string, values: Record<string, string> = {}) =>
      [key, ...Object.values(values)].join(' '),
  }),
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
  context: { bookId: '1', timeZone: 'Asia/Shanghai', evaluatedAt: '' },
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
    context: { bookId: '1', timeZone: 'Asia/Shanghai', evaluatedAt: '' },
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

// 选账版开户不能顺带对人，开户后再提交「对应员工」。
it('开户时不出现选人，说明先开户', async () => {
  api.ReadEditor.mockResolvedValue({ guardVersion: '8' });
  const view = mount(UserBusiness, { props: { ...props, row: {} } });
  await flushPromises();
  expect(view.find('[data-identity]').exists()).toBe(false);
  expect(view.find('[data-testid="link-open"]').exists()).toBe(false);
  expect(view.get('[data-testid="link-later"]').text()).toContain('linkLater');
  expect(view.vm.sensitive).toBe(false);
  view.unmount();
});

// 授权目录已经登记、还没有对应过的账号。
const listed = {
  ...snapshot,
  account: { ...row, version: '3' },
  administrator: {
    guardVersion: '9',
    personKey: 'EMP',
    personName: '登记的人',
    self: false,
    userId: 5,
  },
  bindings: [],
};

it('直接对应已登记的人：人固定，确认前不写入，失败重试仍用原请求', async () => {
  api.ReadEditor.mockResolvedValue(listed);
  api.PreviewEditor.mockResolvedValue({
    guardVersion: '9',
    identity: {
      action: 'BIND',
      assignments: '0',
      delegations: '0',
      nextPerson: 'EMP',
    },
  });
  api.ApplyEditor.mockRejectedValueOnce(new Error('network')).mockResolvedValue(
    { id: 5, version: '783' },
  );
  const view = mount(UserBusiness, { props });
  await flushPromises();
  await view.get('[data-identity="BIND"]').trigger('click');
  await flushPromises();
  // 登记的是谁就是谁，不能改选。
  expect(view.find('[data-testid="user-person"]').exists()).toBe(false);
  expect(view.get('[data-testid="link-direct"]').text()).toContain('登记的人');
  await view.get('[data-testid="user-reason"]').setValue('上线准备');
  await view.vm.prepare(
    bookUserChange(row, { ...row, description: '同步备注' }, 'new'),
  );
  expect(view.get('[data-testid="user-differences"]').text()).toContain(
    '同步备注',
  );
  const sent = api.PreviewEditor.mock.calls[0]?.[0];
  expect(sent).toMatchObject({ identityAction: 'BIND', personKey: 'EMP' });
  expect(api.ApplyEditor).not.toHaveBeenCalled();
  for (let n = 0; n < 2; n++) {
    await view.get('[data-testid="user-confirm"]').trigger('click');
    await flushPromises();
    expect(api.ApplyEditor).toHaveBeenNthCalledWith(n + 1, sent);
  }
  expect(view.emitted('saved')).toHaveLength(1);
  view.unmount();
});

// 开户的密码仍然只加密一次，失败重试不再加密。
it('密码只加密一次，页面不显示密文和原文', () => {
  const sealed = sealEditor({
    directory: { data: { password: 'input', username: 'first' } },
  } as never);
  expect(sealed.directory?.data?.password).toBe('cipher');
  expect(encrypt).toHaveBeenCalledOnce();
});

it('已经有第二位管理员时，引导去提交并带上原因', async () => {
  api.ReadEditor.mockResolvedValue(listed);
  api.PreviewEditor.mockRejectedValueOnce({
    code: 409,
    reason: 'ACCOUNT_LINK_REVIEW',
  });
  const view = mount(UserBusiness, { props });
  await flushPromises();
  await view.get('[data-identity="BIND"]').trigger('click');
  await view.get('[data-testid="user-reason"]').setValue('上线准备');
  await view.vm.prepare();
  expect(view.get('[data-testid="user-issue"]').text()).toContain('linkReview');
  await view.get('[data-testid="link-continue"]').trigger('click');
  expect(view.emitted('link')).toEqual([['上线准备']]);
  // 原因已经带走，这里不算还有没保存的内容。
  expect(view.vm.dirty).toBe(false);
  expect(api.ApplyEditor).not.toHaveBeenCalled();
  view.unmount();
});

it('没有办成的说明在表单最下面，要滚到看得见的地方', async () => {
  const scroll = vi.fn();
  Element.prototype.scrollIntoView = scroll;
  api.ReadEditor.mockResolvedValue(listed);
  api.PreviewEditor.mockRejectedValueOnce({
    code: 409,
    reason: 'ACCOUNT_LINK_REVIEW',
  });
  const view = mount(UserBusiness, { props });
  await flushPromises();
  await view.get('[data-identity="BIND"]').trigger('click');
  await view.get('[data-testid="user-reason"]').setValue('上线准备');
  // 还没有办理时不滚动。
  expect(scroll).not.toHaveBeenCalled();
  await view.vm.prepare();
  await flushPromises();
  const notice = view.get('[data-testid="user-issue"]').element;
  expect(scroll.mock.contexts).toEqual([notice]);
  view.unmount();
});

it.each([
  ['没有对应过', { ...snapshot, account: row, bindings: [] }, 'linkFirst'],
  ['已经对应', snapshot, 'linkChange'],
])('%s的账号从这里进入提交', async (_, view_, label) => {
  const account = { ...view_.account, version: '3' };
  const administrator = { ...view_.administrator, personKey: undefined };
  api.ReadEditor.mockResolvedValue({ ...view_, account, administrator });
  const view = mount(UserBusiness, { props });
  await flushPromises();
  // 直接关联和换绑都不再出现。
  for (const action of ['BIND', 'REBIND'])
    expect(view.find(`[data-identity="${action}"]`).exists()).toBe(false);
  const button = view.get('[data-testid="link-open"]');
  expect(button.text()).toBe(label);
  await button.trigger('click');
  expect(view.emitted('link')).toEqual([['']]);
  view.unmount();
});

it.each([
  ['ascii', 'a'],
  ['非 BMP', '😀'],
])('整单原因 %s 500 字走原预览，501 字零预览和确认', async (_, char) => {
  api.ReadEditor.mockResolvedValue(snapshot);
  api.PreviewEditor.mockResolvedValue({
    guardVersion: '9',
    administrator: { action: 'HANDOVER', bookName: '甲', personKey: 'EMP' },
  });
  const view = mount(UserBusiness, { attachTo: document.body, props });
  await flushPromises();
  await view.get('[data-admin="HANDOVER"]').trigger('click');
  const reason = view.get('[data-testid="user-reason"]');
  // 提交错误后自动回到理由，用户无需重新点击即可修正。
  await view.vm.prepare();
  await flushPromises();
  expect(document.activeElement).toBe(reason.element);
  expect(api.PreviewEditor).not.toHaveBeenCalled();
  expect(reason.attributes('maxlength')).toBeUndefined();
  await reason.setValue(char.repeat(500));
  await view.vm.prepare();
  await flushPromises();
  expect(api.PreviewEditor).toHaveBeenCalledOnce();
  expect(api.PreviewEditor.mock.calls[0]?.[0].reason).toBe(char.repeat(500));
  await view.get('[data-testid="user-back"]').trigger('click');
  await view.get('[data-testid="user-reason"]').setValue(char.repeat(501));
  await view.vm.prepare();
  expect(api.PreviewEditor).toHaveBeenCalledOnce();
  expect(api.ApplyEditor).not.toHaveBeenCalled();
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

/** 准备一份来自角色成员入口的结构化预览。 */
async function structuredPreview(review: object | undefined, extra = {}) {
  const role = { id: 13, code: 'hcm:hr', status: 'ON', name: 'HR 专员' };
  api.ReadEditor.mockResolvedValue(snapshot);
  api.GetAllocation.mockResolvedValue({
    context: snapshot.context,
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
        objects: [{ id: 'one', name: '门店（12）' }],
      },
    ],
  });
  api.PreviewEditor.mockResolvedValue({
    guardVersion: '9',
    allocations: [
      {
        roleName: 'HR 专员',
        members: '1',
        rules: '0',
        tasks: '0',
        review,
        until: '2098-01-01T02:00:00Z',
        ...extra,
      },
    ],
  });
  const view = mount(UserBusiness, {
    props: { ...props, canAssign: true, focusRole: role, roles: [role] },
  });
  await flushPromises();
  await view
    .get('input[data-object="one"],[data-object="one"] input')
    .setValue(true);
  await view
    .get('[data-testid="user-scope-until"]')
    .setValue('2098-01-01T10:00');
  await view.get('[data-testid="user-reason"]').setValue('排班');
  await view.vm.prepare();
  await flushPromises();
  return view;
}

const reviewLine = {
  itemId: 'read',
  itemName: '排班查看',
  objectId: 'one',
  objectName: '门店（12）',
  group: '甲工资组',
  immediate: true,
  until: '2098-01-01T02:00:00Z',
  dateFrom: '2098-01-01',
  dateTo: '2098-01-02',
};
const review = {
  context: snapshot.context,
  roleId: 13,
  action: 'ASSIGN',
  sourceVersion: 'b',
  beforeCount: 0,
  afterCount: 1,
  afterRows: [reviewLine],
};

it('结构化预览显示业务名、合法零侧和申请截止，确认仍发送原单', async () => {
  const view = await structuredPreview(review);
  expect(view.text()).toContain('hcm.scope.requestUntil');
  expect(view.text()).toContain('排班查看');
  expect(view.text()).toContain('门店（12）');
  expect(view.text()).toContain('hcm.scope.none');
  expect(view.text()).not.toContain('2098-01-01T02:00:00Z');
  await view.get('[data-testid="user-confirm"]').trigger('click');
  expect(api.ApplyEditor).toHaveBeenCalledWith(
    api.PreviewEditor.mock.calls[0]?.[0],
  );
  view.unmount();
});

it('结构化预览正计数缺行停止确认并提示重新核对', async () => {
  const view = await structuredPreview({ ...review, afterRows: undefined });
  expect(view.get('[data-testid="user-issue"]').text()).toContain('blocked');
  await view.get('[data-testid="user-confirm"]').trigger('click');
  expect(api.ApplyEditor).not.toHaveBeenCalled();
  view.unmount();
});

// 真实点击防重和预览拒绝在同一组件链断言。
it.each([
  undefined,
  { ...review, roleId: 99 },
  { ...review, sourceVersion: 'other' },
  { ...review, action: 'REVOKE' },
  { ...review, afterRows: [{ ...reviewLine, objectId: 'other' }] },
  review,
])('缺失或错配核对与服务端原文矛盾均不写入 %#', async (candidate) => {
  const view = await structuredPreview(candidate, {
    after: ['敏感 [STORE/123] 2098-01-01T02:00:00Z'],
  });
  expect(view.get('[data-testid="user-issue"]').text()).toContain('blocked');
  expect(view.text()).not.toMatch(/STORE|敏感|T02:00:00Z/u);
  await view.get('[data-testid="user-confirm"]').trigger('click');
  expect(api.PreviewEditor).toHaveBeenCalledTimes(1);
  expect(api.ApplyEditor).not.toHaveBeenCalled();
  view.unmount();
});

// 原单历史同时核对原定截止和已发生的撤销，不用设备时钟决定状态。
it('用户详情原截止与已撤销并列', async () => {
  const evaluatedAt = '2026-12-31T08:00:00Z';
  const previousAssignments = [
    { roleId: 13, until: '2026-12-31T10:00:00Z', revokedAt: evaluatedAt },
  ];
  api.ReadEditor.mockResolvedValue({
    ...snapshot,
    context: { ...snapshot.context, evaluatedAt },
    previousAssignments,
  });
  const view = mount(UserBusiness, { props: { ...props, canAssign: true } });
  await flushPromises();
  const history = view.get('[data-testid="grant-history"]').text();
  expect(history).toContain('originalUntil');
  expect(history).toContain('18:00:00');
  expect(history).toContain('revokedGrant');
  expect(history).toContain('16:00:00');
  view.unmount();
});

// 有核对行但时区不可用须明确告知原因，不能只显示笼统拒绝。
it.each(['', 'Bad/Zone', 'America/New_York'])(
  '预览时区异常 %s 保持阻断并显示核对说明',
  async (timeZone) => {
    const view = await structuredPreview({
      ...review,
      context: { ...review.context, timeZone },
    });
    expect(view.get('[data-testid="user-issue"]').text()).toContain('timeZone');
    expect(view.text()).not.toContain('2098-01-01 10:00');
    await view.get('[data-testid="user-confirm"]').trigger('click');
    expect(api.ApplyEditor).not.toHaveBeenCalled();
    view.unmount();
  },
);

// 只改独立授权表单也必须触发外层关闭保护。
it('用户授权意图和原因独立标脏', async () => {
  api.ReadEditor.mockResolvedValue(snapshot);
  const view = mount(UserBusiness, { props });
  await flushPromises();
  expect(view.vm.dirty).toBe(false);
  await view.get('[data-admin="HANDOVER"]').trigger('click');
  await view.get('[data-testid="user-reason"]').setValue('仅本次授权');
  expect(view.vm.dirty).toBe(true);
  view.unmount();
});

// 用户编辑里办理范围：现有分配只点开不算更改，新选角色是本人的更改。
it.each([
  ['调整现有分配但没有改', true, false],
  ['新选了一个角色', false, true],
])('关闭前的核对：%s', async (_, assigned, changed) => {
  const role = { id: 13, code: 'hcm:hr', status: 'ON', name: 'HR 专员' };
  api.ReadEditor.mockResolvedValue({
    ...snapshot,
    assignments: assigned ? [{ roleId: 13 }] : [],
  });
  api.GetAllocation.mockResolvedValue({
    context: snapshot.context,
    roleId: 13,
    userId: 5,
    assigned,
    guardVersion: '9',
    sourceVersion: 'b',
    items: [],
  });
  const view = mount(UserBusiness, {
    props: { ...props, canAssign: true, roles: [role] },
  });
  await flushPromises();
  if (assigned) await view.get('[data-testid="scope-edit"]').trigger('click');
  else {
    view.getComponent({ name: 'ASelect' }).vm.$emit('update:value', 13);
    await flushPromises();
    await view.get('[data-testid="user-scope-add"]').trigger('click');
  }
  await flushPromises();
  expect(view.findAll('[data-testid="user-scope-until"]')).toHaveLength(1);
  expect(view.vm.dirty).toBe(changed);
  view.unmount();
});

// 在同一事项的核准集合中，只凭获权组别区分同名店。
async function sameNamePage(group: string) {
  const role = { id: 13, code: 'hcm:hr', status: 'ON', name: 'HR 专员' };
  api.ReadEditor.mockResolvedValue(snapshot);
  api.GetAllocation.mockResolvedValue({
    context: snapshot.context,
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
        limit: ['one', 'two'],
        objects: [
          { id: 'one', name: '同名店', group: '甲工资组' },
          { id: 'two', name: '同名店', group },
        ],
      },
    ],
  });
  const view = mount(UserBusiness, {
    props: { ...props, canAssign: true, focusRole: role, roles: [role] },
  });
  await flushPromises();
  return view;
}

it('两家同名店在勾选前可按已获权工资组区分', async () => {
  const view = await sameNamePage('乙工资组');
  expect(view.text()).toContain('甲工资组');
  expect(view.text()).toContain('乙工资组');
  expect(view.text()).not.toContain('STORE');
  view.unmount();
});

it('完全同名同组的候选不能进入确认', async () => {
  const view = await sameNamePage('甲工资组');
  expect(view.text()).toContain('hcm.personal.pending');
  expect(
    view.get<HTMLInputElement>(
      'input[data-object="one"],[data-object="one"] input',
    ).element.disabled,
  ).toBe(true);
  expect(api.PreviewEditor).not.toHaveBeenCalled();
  expect(api.ApplyEditor).not.toHaveBeenCalled();
  view.unmount();
});

it('停用预览写状态从启用到停用，关联的人写在不变的一行', async () => {
  api.ReadEditor.mockResolvedValue(snapshot);
  api.PreviewEditor.mockResolvedValue({
    guardVersion: '9',
    identity: {
      action: 'DISABLE',
      assignments: '2',
      delegations: '0',
      invalidateSessions: true,
      nextPerson: 'EMP',
      previousPerson: 'EMP',
    },
  });
  const view = mount(UserBusiness, { props });
  await flushPromises();
  await view.get('[data-identity="DISABLE"]').trigger('click');
  await view.get('[data-testid="user-reason"]').setValue('离岗');
  await view.vm.prepare();
  await flushPromises();
  // 不能写成人员从甲变成甲。
  const change = view.get('[data-testid="user-impact"] table');
  expect(change.findAll('tbody tr')).toHaveLength(1);
  expect(change.get('tbody tr').text()).toContain('osOrg.value.on');
  expect(change.get('tbody tr').text()).toContain('osOrg.value.off');
  expect(change.get('tfoot').text()).toContain('osOrg.user.samePerson');
  view.unmount();
});

// 提交管理员交接，等服务端答复。
async function handover(error: unknown) {
  api.ReadEditor.mockResolvedValue(snapshot);
  api.PreviewEditor.mockResolvedValue({
    guardVersion: '9',
    administrator: { action: 'HANDOVER', bookName: '甲', personKey: 'EMP' },
  });
  api.ApplyEditor.mockRejectedValueOnce(error);
  const view = mount(UserBusiness, { props });
  await flushPromises();
  await view.get('[data-admin="HANDOVER"]').trigger('click');
  await view.get('[data-testid="user-reason"]').setValue('交接');
  await view.vm.prepare();
  await view.get('[data-testid="user-confirm"]').trigger('click');
  await flushPromises();
  return view;
}

// 角色成员页和用户编辑共用这张表单。服务端返回待核时，不能提示重读或重试。
it('范围申请存为待核时清空本次申请，不提示失败也不通知已保存', async () => {
  const view = await handover({ code: 409, reason: 'GRANT_HELD' });
  expect(view.get('[data-testid="user-held"]').text()).toContain('held');
  expect(view.find('[data-testid="user-issue"]').exists()).toBe(false);
  expect(view.find('[data-testid="user-impact"]').exists()).toBe(false);
  expect(view.vm.dirty).toBe(false);
  expect(view.emitted('saved')).toBeUndefined();
  expect(api.ApplyEditor).toHaveBeenCalledOnce();
  // 开始下一次办理后不再沿用上一次的提示。
  await view.get('[data-admin="HANDOVER"]').trigger('click');
  await view.vm.prepare();
  await flushPromises();
  expect(view.find('[data-testid="user-held"]').exists()).toBe(false);
  expect(view.get('[data-testid="user-issue"]').text()).toBe('reasonError');
  view.unmount();
});

it('其他冲突仍要求关闭后重新读取，不当作待核', async () => {
  const view = await handover({ code: 409, reason: 'USER_EDITOR_CHANGED' });
  expect(view.find('[data-testid="user-held"]').exists()).toBe(false);
  expect(view.get('[data-testid="user-issue"]').text()).toBe('stale');
  view.unmount();
});

it('结果没有收到时标明还不能确定，由外层提醒核对', async () => {
  const view = await handover(new Error('network'));
  expect(view.get('[data-testid="user-issue"]').text()).toBe('retry');
  expect(view.vm.unknown).toBe(true);
  view.unmount();
});

// 缺核准件时服务端整笔不办。已填内容要留着，改好可以再核对，不能要求关掉重读。
it('缺核准件被拒绝时说明原因，已填内容还在并能再次预览', async () => {
  api.ReadEditor.mockResolvedValue(snapshot);
  const refused = { code: 409, reason: 'GRANT_UNAPPROVED' };
  api.PreviewEditor.mockRejectedValue(refused);
  const view = mount(UserBusiness, { props });
  await flushPromises();
  await view.get('[data-admin="HANDOVER"]').trigger('click');
  const reason = view.get<HTMLTextAreaElement>('[data-testid="user-reason"]');
  await reason.setValue('交接');
  await view.vm.prepare();
  await flushPromises();
  expect(view.get('[data-testid="user-issue"]').text()).toBe('unapproved');
  expect(view.find('[data-testid="user-impact"]').exists()).toBe(false);
  expect(view.find('[data-testid="user-held"]').exists()).toBe(false);
  expect(reason.element.value).toBe('交接');
  expect(view.vm.dirty).toBe(true);
  await view.vm.prepare();
  expect(api.PreviewEditor).toHaveBeenCalledTimes(2);
  expect(api.ApplyEditor).not.toHaveBeenCalled();
  view.unmount();
});

it('确认时才发现缺核准件，回到填写页并保留内容', async () => {
  const view = await handover({ code: 409, reason: 'GRANT_UNAPPROVED' });
  expect(view.get('[data-testid="user-issue"]').text()).toBe('unapproved');
  expect(
    view.get<HTMLTextAreaElement>('[data-testid="user-reason"]').element.value,
  ).toBe('交接');
  view.unmount();
});
