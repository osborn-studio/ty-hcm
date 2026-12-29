// 挂载处置栏，核实实际可见按钮和提交后的恢复路径。
import { createApp, nextTick } from 'vue';

import { flushPromises } from '@vue/test-utils';
import { notification } from 'ant-design-vue';
import { beforeEach, expect, it, vi } from 'vitest';

import DecisionBar from './decision-bar.vue';

// 不发送请求，保留正式预览和确认逻辑。
const api = vi.hoisted(() => ({
  PreviewPersonnelApproval: vi.fn(), // 预览和结果
  ChangePersonnelApproval: vi.fn(), // 实际变更
  saveFailure: vi.fn(), // 公共原因弹窗收到的保存错误
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('ant-design-vue', () => ({
  notification: { warning: vi.fn(), info: vi.fn(), success: vi.fn() },
}));
vi.mock('#/api', async () => ({
  ...(await import('../../../../../api/composables/personnel-command')),
  ...(await import('../../../../../api/composables/personnel')),
  usePersonnel: () => ({ approval: api }),
}));

// 保留公用原因弹窗的公开接口。
vi.mock('../../../personnel/shared', () => ({
  PersonnelReason: {
    props: ['save'],
    data: () => ({ visible: false }),
    methods: {
      open(this: { visible: boolean }) {
        this.visible = true;
      },
    },
    // 和公共原因弹窗一样，记录失败并保留原输入。
    setup: () => ({ saveFailure: api.saveFailure }),
    template: `<button class="reason" v-if="visible" @click="save('交独立人员复核').catch(saveFailure)">确认核对</button>`,
  },
}));

// 合成受阻单据。
const base = {
  caseId: '009', // 单据号
  version: '09', // 单据版本
  executionVersion: '03', // 指令版本
  generation: 1, // 代次
  state: 'APPROVED', // 已批
  revision: 1, // 修订
  kind: 'MOVE', // 异动
};

// 只替换外围控件，保留真实双向绑定。
function controls(app: ReturnType<typeof createApp>) {
  for (const name of ['a-form', 'a-form-item'])
    app.component(name, { template: '<div><slot/></div>' });
  app.component('a-alert', {
    props: ['message'],
    template: '<p>{{message}}</p>',
  });
  app.component('a-button', { template: '<button><slot/></button>' });
  app.component('a-textarea', {
    props: ['value'],
    template:
      '<textarea :value="value" @input="$emit(\'update:value\', $event.target.value)" />',
  });
  app.component('a-modal', {
    props: ['open'],
    template:
      '<aside v-if="open"><slot/><button @click="$emit(\'ok\')">确认</button></aside>',
  });
}

// 独立核权建单时只给一项动作。
function mount(actions: string[], execution = 'BLOCKED', review = false) {
  const conflict = vi.fn();
  const ticket = {
    ...base,
    execution,
    actions,
    kind: review ? 'NAME' : 'MOVE',
  };
  const app = createApp(DecisionBar, {
    ticket,
    pool: review ? 'some' : undefined,
    disabled: false,
    onConflict: conflict,
  });
  controls(app);
  const host = document.createElement('div');
  app.mount(host);
  return { host, app, conflict };
}

// 只点击存在的按钮，找不到时测试直接失败。
async function click(host: HTMLElement, selector = 'footer button:last-child') {
  const button = host.querySelector<HTMLButtonElement>(selector);
  expect(button).toBeTruthy();
  button?.click();
  await nextTick();
}

// 覆盖用户键入和草稿回显。
function fill(host: HTMLElement, reason: string) {
  for (const [i, area] of host.querySelectorAll('textarea').entries()) {
    area.value = i === 0 ? reason : '核实记录';
    area.dispatchEvent(new Event('input'));
  }
}
beforeEach(() => {
  vi.resetAllMocks();
  api.PreviewPersonnelApproval.mockResolvedValue({ proof: '预览' });
});

// 查询结果遇到失效决定必须先重读，不能无限回查。
it('断线后只允许查询，回查遇到版本冲突转到查看最新内容', async () => {
  const { host, app, conflict } = mount(['RESTORE']);
  api.ChangePersonnelApproval.mockRejectedValueOnce({ code: 503 });
  await click(host);
  expect(api.ChangePersonnelApproval).not.toHaveBeenCalled();
  await click(host, 'aside button');
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelBlocked.lookup'),
  );
  expect(host.textContent).not.toContain('action.RESTORE');
  api.PreviewPersonnelApproval.mockRejectedValueOnce({ code: 409 });
  await click(host);
  await vi.waitFor(() => expect(conflict).toHaveBeenCalledOnce());
  expect(api.ChangePersonnelApproval).toHaveBeenCalledTimes(1);
  app.unmount();
});

// 终止弹窗保留用户的原有输入。
it('终止核对原因和依据，明确失败时保留草稿', async () => {
  const { host, app } = mount(['TERMINATE']);
  await click(host);
  expect(host.textContent).toContain('effect.moveEnded');
  fill(host, '不想办了');
  await click(host, 'aside button');
  expect(api.PreviewPersonnelApproval).not.toHaveBeenCalled();
  fill(host, '岗位撤销');
  api.ChangePersonnelApproval.mockRejectedValueOnce({ code: 429 });
  await click(host, 'aside button');
  await vi.waitFor(() => expect(host.textContent).toContain('personnel.busy'));
  expect(host.querySelector('textarea')?.value).toBe('岗位撤销');
  expect(api.ChangePersonnelApproval.mock.calls[0]?.[0].reason).toBe(
    '岗位撤销\n核实记录',
  );
  app.unmount();
});

// 回避人员不展示无法办理的操作。
it('详情返回空授权时只有关闭按钮', () => {
  const { host, app } = mount([]);
  expect(host.textContent).toBe('personnelBlocked.close');
  app.unmount();
});

// 核对重派完成后原单仍须核对。
const reassigned = {
  caseId: base.caseId, // 原单
  resultAction: 'REASSIGN_NAME', // 同名重派
  state: 'REASSIGNED', // 已分派
};

// 单独核对的同名重派必须经过原因弹窗，不走提交审批。
it('请人核对同名需要确认原因，提交只使用核对动作', async () => {
  const { host, app } = mount(['REASSIGN_NAME'], 'BLOCKED', true);
  expect(host.textContent).toContain('action.REASSIGN_NAME');
  await click(host);
  expect(api.ChangePersonnelApproval).not.toHaveBeenCalled();
  api.ChangePersonnelApproval.mockResolvedValue(reassigned);
  await click(host, '.reason');
  await vi.waitFor(() =>
    expect(api.ChangePersonnelApproval).toHaveBeenCalledOnce(),
  );
  expect(api.ChangePersonnelApproval.mock.calls[0]?.[0]).toMatchObject({
    reason: '交独立人员复核',
    action: 'REASSIGN_NAME',
  });
  app.unmount();
});

// 失败后重试保留原始错误类别，同一原因和请求号成功后不再提示失败。
it('核对重派限流后原号重试，成功时只报告已重派', async () => {
  const { host, app } = mount(['REASSIGN_NAME'], 'BLOCKED', true);
  api.ChangePersonnelApproval.mockRejectedValueOnce({
    code: 429,
  }).mockResolvedValueOnce(reassigned);
  await click(host);
  await click(host, '.reason');
  await flushPromises();
  expect(api.saveFailure).toHaveBeenCalledWith({ code: 429 });
  // 继续使用同一份原因和请求号。
  await click(host, '.reason');
  await flushPromises();
  const [first, second] = api.ChangePersonnelApproval.mock.calls;
  expect(second).toEqual(first);
  expect(api.saveFailure).toHaveBeenCalledTimes(1);
  expect(notification.success).toHaveBeenCalledWith(
    expect.objectContaining({ message: 'personnelBlocked.reassigned' }),
  );
  app.unmount();
});

// 被动打开的受阻详情没有本次操作号，仅在详情明确允许时刷新工作台。
it('结果待核只显示详情给出的查询，不以旧状态补操作', async () => {
  const hidden = mount([], 'CHECKING');
  expect(hidden.host.textContent).toBe('personnelBlocked.close');
  hidden.app.unmount();
  // 查单不发变更，只有本人发出过的操作才有原号。
  const { host, app } = mount(['CHECK'], 'CHECKING');
  expect(host.textContent).toContain('personnelBlocked.lookup');
  expect(host.textContent).not.toContain('action.RESTORE');
  await click(host);
  expect(api.ChangePersonnelApproval).not.toHaveBeenCalled();
  app.unmount();
});

// 确认收到待核回执同样不能重新提交，连续回查直到本次受理结果明确。
it('恢复确认仍在核对时保留原号，反复查询不重复办理', async () => {
  const { host, app } = mount(['RESTORE']);
  const pending = { caseId: base.caseId, execution: 'CHECKING' };
  api.ChangePersonnelApproval.mockResolvedValueOnce(pending);
  await click(host);
  await click(host, 'aside button');
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelBlocked.lookup'),
  );
  expect(host.textContent).not.toContain('action.RESTORE');
  // 首次仍未明，第二次已恢复。
  const result = { ...pending, resultAction: 'RESTORE' };
  await checkPending(host, result);
  await checkPending(host, { ...result, execution: 'READY' });
  expect(host.textContent).not.toContain('personnelBlocked.lookup');
  expect(api.ChangePersonnelApproval).toHaveBeenCalledTimes(1);
  app.unmount();
});

// 每次查询只带本人刚才提交的原号。
async function checkPending(host: HTMLElement, result: object) {
  api.PreviewPersonnelApproval.mockResolvedValueOnce(result);
  const expected = api.PreviewPersonnelApproval.mock.calls.length + 1;
  await click(host);
  // 等本次回查结束，下一次点击才是独立查询。
  await flushPromises();
  await vi.waitFor(() =>
    expect(api.PreviewPersonnelApproval).toHaveBeenCalledTimes(expected),
  );
  expect(api.PreviewPersonnelApproval).toHaveBeenLastCalledWith({
    action: 'RESTORE',
    caseId: base.caseId,
    resultOnly: true,
    requestId: api.ChangePersonnelApproval.mock.calls[0]?.[0].requestId,
  });
}
