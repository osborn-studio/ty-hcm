// 在内存 DOM 验证列表与抽屉的边界，只传原单定位。
import { createApp, nextTick } from 'vue';

import { afterEach, expect, it, vi } from 'vitest';

import { EntryVerifyDrawer } from '../index';

const api = vi.hoisted(() => ({
  verify: { ReadEntryVerification: vi.fn(), VerifyEntryItem: vi.fn() },
  approval: {
    PreviewPersonnelApproval: vi.fn(),
    ChangePersonnelApproval: vi.fn(),
  },
}));
vi.mock('#/api', async () => ({
  ...(await import('../../../../../api/composables/personnel-command')),
  ...(await import('../../../../../api/composables/personnel')),
  usePersonnel: () => api,
  personnelApi: { PersonnelCapabilities: async () => ({ items: [] }) },
  onPersonnelClear: vi.fn(),
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('@vben/common-ui', () => ({
  useVbenDrawer: (options: { onOpenChange: (value: boolean) => void }) => [
    {
      template:
        '<section><slot name="title"/><slot/><slot name="footer"/></section>',
    },
    {
      open: () => options.onOpenChange(true),
      close: () => options.onOpenChange(false),
    },
  ],
}));
vi.mock('../../entry-action.vue', () => ({
  default: { props: ['action'], template: '<section>{{action}}</section>' },
}));
vi.mock('ant-design-vue', () => ({
  Alert: { props: ['message'], template: '<p>{{message}}<slot/></p>' },
  Modal: {
    props: ['open', 'title'],
    template:
      '<aside v-if="open">{{title}}<slot/><slot name="footer"/><button @click="$emit(\'ok\')">确认</button></aside>',
  },
  Radio: { template: '<span><slot/></span>' },
  RadioGroup: { template: '<div><slot/></div>' },
  notification: { success: vi.fn() },
  Checkbox: { template: '<span/>' },
}));
vi.mock('#/views/app/personnel/shared', async () => {
  const empty = { template: '<div/>' };
  const { default: PersonnelState } = await import(
    '../../../personnel/shared/personnel-state.vue'
  );
  const masked = await import('../../../personnel/shared/personnel-masked.vue');
  return {
    PersonnelMasked: masked.default,
    PersonnelState,
    PersonnelPhoto: {
      props: ['label'],
      template: '<figure>{{label}}</figure>',
    },
    PersonnelReason: empty,
    PersonnelCompare: empty,
    PersonnelHistory: empty,
    PersonnelSteps: empty,
    PersonnelTag: empty,
    PersonnelUpload: empty,
  };
});

const target = {
  caseId: '001',
  version: '006',
  revisionId: '007',
  fillEpoch: '008',
};
const details = {
  target,
  revisionNo: '3',
  expectedVersion: '9',
  stage: 'VERIFY',
  employeeName: '虚构甲',
  items: [{ item: 'name', state: 'PASSED', generation: 1 }],
  names: { store: '本单门店', position: '本单岗位' },
};
let app: ReturnType<typeof createApp>;
afterEach(() => {
  app.unmount();
  vi.resetAllMocks();
});

// 原件仅在后端返回对应材料时挂载。
async function render(data: object) {
  const row = { ...details, ...data };
  api.verify.ReadEntryVerification.mockResolvedValue(row);
  const done = vi.fn();
  const action = vi.fn();
  app = createApp(EntryVerifyDrawer, {
    caseId: target.caseId,
    onDone: done,
    onAction: action,
  });
  app.component('a-button', { template: '<button><slot/></button>' });
  app.component('a-tag', { template: '<span><slot/></span>' });
  app.component('a-input', { template: '<input/>' });
  const root = document.createElement('div');
  app.mount(root);
  await vi.waitFor(() => expect(root.textContent).toContain('虚构甲'));
  const button = (key: string) =>
    [...root.querySelectorAll('button')].find((node) =>
      node.textContent?.includes(key),
    );
  return { root, button, action, done };
}

it('没有原件、修改权限和编制信息时不出现空标题和入口，关窗只发 done', async () => {
  const { root, button, done } = await render({ actions: ['VERIFY'] });
  expect(root.querySelector('figure')).toBeNull();
  expect(button('editJob')).toBeUndefined();
  expect(button('submit')).toBeUndefined();
  button('back')?.click();
  await nextTick();
  expect(done).toHaveBeenCalledOnce();
});

it.each([
  ['EDIT_JOB', 'editJob'],
  ['EDIT_PROXY', 'editProxy'],
  ['TAKE_OVER', 'takeover'],
])('按后端动作 %s 只传动作和 caseId', async (code, key) => {
  const { button, action } = await render({
    actions: [code],
    duplicate: 'CONTACT',
  });
  button(key)?.click();
  await nextTick();
  expect(action).toHaveBeenCalledWith(
    code === 'TAKE_OVER' ? 'TAKEOVER' : code,
    '001',
  );
});

it('没有编制时标出门店岗位并禁止送审，保留已通过项目', async () => {
  const { root, button } = await render({
    actions: ['VERIFY', 'SUBMIT'],
    positionFree: 0,
    blockers: ['CAPACITY'],
    originals: [{ category: 'ID_FRONT', assetId: '01', edition: '02' }],
  });
  expect(root.textContent).toContain('本单门店 · 本单岗位');
  expect(root.textContent).toContain('personnel-verify.noVacancy');
  expect(root.textContent).toContain('personnel-verify.passed');
  expect(root.querySelector('figure')?.textContent).toContain(
    'myEntry.ID_FRONT',
  );
  expect(button('submit')?.disabled).toBe(true);
});

it('全部核验通过但被编制或工号拦住时，保留不能点的送审按钮并指明去哪里看原因', async () => {
  const { root, button } = await render({
    actions: ['VERIFY'],
    numberStatus: '暂时没有余量',
    blockers: ['NUMBER'],
  });
  // 后端不给送审动作时，页面不能只剩一个保存按钮。
  expect(button('personnel-verify.submit')?.disabled).toBe(true);
  expect(root.textContent).toContain('personnel-verify.staffFull');
  expect(root.textContent).toContain('osEntry.verify.held');
  button('personnel-verify.submit')?.click();
  await nextTick();
  expect(api.approval.PreviewPersonnelApproval).not.toHaveBeenCalled();
});

it('还有待核项，或没有核验权时，不出现送审按钮', async () => {
  const { root, button } = await render({
    actions: ['VERIFY'],
    blockers: ['CAPACITY'],
    positionFree: 0,
    items: [{ item: 'name', state: 'PENDING', generation: 1 }],
  });
  expect(button('personnel-verify.submit')).toBeUndefined();
  expect(root.textContent).not.toContain('osEntry.verify.held');
  app.unmount();
  const viewer = await render({ actions: ['VIEW'], blockers: ['CAPACITY'] });
  expect(viewer.button('personnel-verify.submit')).toBeUndefined();
});

it('代录未确认展示风险，预览后才送审批，审批中按详情动作开放撤回', async () => {
  const { button, root } = await render({
    actions: ['SUBMIT'],
    mode: 'PROXY',
    confirmation: '本人未确认',
    numberStatus: '可申请新工号',
  });
  api.approval.PreviewPersonnelApproval.mockResolvedValue({
    caseId: '001',
    revisionNo: '3',
    version: '9',
    revisionId: target.revisionId,
    proof: '预览',
  });
  api.approval.ChangePersonnelApproval.mockResolvedValue({
    caseId: '001',
    state: 'PENDING',
  });
  button('submit')?.click();
  await vi.waitFor(() =>
    expect(root.querySelector('aside')?.textContent).toContain(
      'personnel-verify.unconfirmed',
    ),
  );
  expect(api.approval.ChangePersonnelApproval).not.toHaveBeenCalled();
  api.verify.ReadEntryVerification.mockResolvedValue({
    ...details,
    stage: 'APPROVING',
    actions: ['WITHDRAW'],
    generation: 2,
  });
  button('确认')?.click();
  await vi.waitFor(() => expect(button('withdraw')).toBeTruthy());
  expect(api.approval.ChangePersonnelApproval).toHaveBeenCalledOnce();
  expect(api.verify.ReadEntryVerification.mock.lastCall?.[0]).toEqual({
    caseId: '001',
    purpose: 'DETAIL',
  });
});
it.each([
  ['REHIRE', 'byRehire'],
  ['EXISTING', 'byRecord'],
])('仅后端允许 %s 时转专号核实，不直接合并账号', async (duplicate, key) => {
  const { root, button } = await render({
    duplicate,
    duplicateActions: [duplicate],
    actions: ['VERIFY'],
  });
  button(key)?.click();
  await nextTick();
  expect(root.textContent).toContain('PAUSE');
  expect(root.textContent).toContain('personnel-verify.ownership');
  expect(api.approval.ChangePersonnelApproval).not.toHaveBeenCalled();
});
it('已经绑定原档案直接继续核验，无重复入口和旧档案内容', async () => {
  const { root, button } = await render({
    duplicate: 'REHIRE',
    actions: ['VERIFY'],
  });
  expect(button('byRehire')).toBeUndefined();
  expect(root.textContent).toContain('personnel-verify.linked');
});
it('免占编制不提示占住或余量用尽', async () => {
  const { root } = await render({
    positionFree: 0,
    arrangement: { balance: 'EXEMPT', exemptReason: '劳务免占' },
  });
  expect(root.textContent).toContain('劳务免占');
  expect(root.textContent).not.toContain('noVacancy');
});

// 审批中的单子按办理详情读取，工资要点「查看」才取，只问这一项。
it('送审后工资默认遮住，点了才按原单取这一项', async () => {
  const masked = { salary: '' };
  const { root } = await render({
    stage: 'APPROVING',
    arrangement: {},
    masked,
  });
  expect(root.textContent).toContain('••••••');
  const arrangement = { salary: '6300.00' };
  api.verify.ReadEntryVerification.mockResolvedValue({ target, arrangement });
  root.querySelector<HTMLButtonElement>('button[aria-label]')?.click();
  await vi.waitFor(() => expect(root.textContent).toContain('6300.00'));
  expect(api.verify.ReadEntryVerification).toHaveBeenLastCalledWith({
    caseId: target.caseId,
    purpose: 'DETAIL',
    reveal: 'salary',
  });
});

// 全部已通过的单据点送审，由后端给出不同的失败。
async function submitFailed(code: number) {
  const page = await render({ actions: ['SUBMIT'] });
  api.approval.PreviewPersonnelApproval.mockRejectedValue(
    Object.assign(new Error('PER_INVALID'), { code }),
  );
  page.button('submit')?.click();
  await vi.waitFor(() =>
    expect(page.root.querySelector('footer [role=alert]')).not.toBeNull(),
  );
  return page;
}

it('没办成时在按钮旁说明原因，并写明结论还在', async () => {
  const { root } = await submitFailed(400);
  expect(root.querySelector('footer')?.textContent).toContain(
    'osEntry.verify.draftKept',
  );
});

it('别人改过资料时不说结论还在，并给出查看最新内容的入口', async () => {
  const { root, button } = await submitFailed(409);
  expect(root.textContent).not.toContain('osEntry.verify.draftKept');
  expect(root.textContent).toContain('personnel-verify.reviewAgain');
  expect(button('accept')).toBeTruthy();
});

it('已有送审入口时它是唯一的主按钮，没有退回项时不显示退回 0 项', async () => {
  const { root, button } = await render({
    actions: ['VERIFY', 'RETURN_FIELDS', 'SUBMIT'],
  });
  const main = [...root.querySelectorAll('button[type=primary]')];
  expect(main.map((node) => node.textContent?.trim())).toEqual([
    'personnel-verify.submit',
  ]);
  expect(button('sendBack')).toBeUndefined();
});

it('还有项目没结论时写明差几项', async () => {
  const { root } = await render({
    actions: ['VERIFY'],
    items: [{ item: 'name', state: 'PENDING', generation: 1 }],
  });
  const foot = root.querySelector('footer');
  expect(foot?.textContent).toContain('osEntry.verify.undecided');
  expect(foot?.querySelector('button[type=primary]')?.textContent).toContain(
    'personnel-verify.save',
  );
});

it('没有可办的事时不留空的操作条', async () => {
  const { root } = await render({ stage: 'RETURNED', actions: [] });
  expect(root.querySelector('footer')).toBeNull();
});
