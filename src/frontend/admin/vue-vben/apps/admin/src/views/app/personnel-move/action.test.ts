// 图 41、44 删除和送审等待原结果时，按钮只允许查证。
import { createApp } from 'vue';

import { beforeEach, expect, it, vi } from 'vitest';

import Action from './action.vue';

// 复用实际人事命令和表单动作，只替换远程调用。
const calls = vi.hoisted(() => ({
  read: vi.fn(), // 编辑回查
  pay: vi.fn(), // 原稿工资
  list: vi.fn(), // 单据名单
  remove: vi.fn(), // 删除
  preview: vi.fn(), // 审批预览或只读结果
  change: vi.fn(), // 确认送审
}));
vi.mock('#/api', async () => ({
  ...(await import('../../../api/composables/personnel-command')),
  ...(await import('../../../api/composables/personnel')),
  ...(await import('../../../api/composables/personnel-labels')),
  usePersonnel: () => ({
    move: {
      ListPersonnelMoves: calls.list,
      ReadPersonnelMovePay: calls.pay,
      VoidPersonnelPageRevision: calls.remove,
    },
    approval: {
      ReadPersonnelPageCompare: calls.read,
      PreviewPersonnelApproval: calls.preview,
      ChangePersonnelApproval: calls.change,
    },
  }),
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string, params?: { kind?: string }) => params?.kind ?? key,
}));
vi.mock('ant-design-vue', () => ({
  Modal: {
    props: ['title'],
    template: '<div>{{title}}<slot/><slot name="footer"/></div>',
  },
  Alert: { props: ['message'], template: '<p>{{message}}</p>' },
  notification: { success: vi.fn() },
}));
vi.mock('../personnel/shared', () => ({
  PersonnelState: { template: '<section><slot/></section>' },
  PersonnelReason: { methods: { close: vi.fn() }, template: '<i/>' },
  PersonnelTag: { template: '<i/>' },
}));
vi.mock('./checks.vue', () => ({ default: { template: '<i/>' } }));

// 原单定位使用文字，避免大单号丢失精度。
const original = {
  caseId: '9007199254740999',
  revisionId: '22',
  revisionNo: '1',
};
const row = {
  ...original,
  version: '12',
  actions: ['DELETE', 'SUBMIT'],
  generation: '0',
  progress: '待提交',
};
beforeEach(() => {
  vi.resetAllMocks();
  calls.list.mockResolvedValue({ items: [row] });
});

// 挂载真实确认窗口。
function dialog(action: string) {
  const done = vi.fn();
  const app = createApp(Action, { action, row, onDone: done });
  const host = document.createElement('div');
  app.component('a-select', { template: '<i/>' });
  app.component('a-button', { template: '<button><slot/></button>' });
  app.mount(host);
  // 只点击当前可见的操作。
  async function click(name: string) {
    const button = () =>
      [
        ...host.querySelectorAll<HTMLButtonElement>('button[loading="false"]'),
      ].find((el) => el.textContent?.endsWith(name));
    await vi.waitFor(() => expect(button()).toBeTruthy());
    button()?.click();
  }
  return { app, done, click, host };
}

// 等待上次请求结束才能查证。
async function mount(action: string) {
  const modal = dialog(action);
  await modal.click(action === 'SUBMIT' ? '.proceed' : '.DELETE');
  await modal.click('.QUERY');
  return modal;
}

// 复核晋升的标题和图 41 列表使用相同的业务词条。
it('确认生效使用对照返回的晋升名称，不按调动轴显示', async () => {
  calls.read.mockResolvedValueOnce({
    comparison: { kind: 'TRANSFER', moveType: '晋升' },
  });
  const { app, host } = dialog('APPLY');
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnel.move_PROMOTE'),
  );
  app.unmount();
});

// 已审批调薪只能按执行授权核对本单，无须查询原稿工资。
it.each(['APPLY', 'CONFIRM_CANCEL'])('%s 不额外读取工资', async (action) => {
  calls.read.mockResolvedValueOnce({
    comparison: { kind: 'PAY', payComparison: true },
  });
  calls.pay.mockRejectedValueOnce({ code: 403 });
  const { app, host } = dialog(action);
  await vi.waitFor(() => expect(calls.read).toHaveBeenCalledOnce());
  await vi.waitFor(() => expect(host.textContent).toContain(action));
  expect(calls.pay).not.toHaveBeenCalled();
  app.unmount();
});

// 作废成功后原单已从列表消失，只有原回执能证明成功。
it('删除结果未知按原稿三项和请求号查证，不重删', async () => {
  calls.remove.mockRejectedValueOnce({ code: 503 });
  calls.read.mockResolvedValueOnce({ result: { ...original, state: 'VOID' } });
  const { app, done } = await mount('DELETE');
  await vi.waitFor(() => expect(done).toHaveBeenCalledOnce());
  expect(calls.read).toHaveBeenCalledWith({
    ...original,
    resultAction: 'VOID',
    requestId: calls.remove.mock.calls[0]?.[0].requestId,
  });
  expect(calls.list).not.toHaveBeenCalled();
  expect(calls.remove).toHaveBeenCalledOnce();
  app.unmount();
});

// 回执不一致时继续只读，不能报告成功或重新提交。
it('其他原稿的删除回执不能解除本单待查状态', async () => {
  calls.remove.mockRejectedValueOnce({ code: 503 });
  calls.read.mockResolvedValue({
    result: { ...original, revisionId: '23', state: 'VOID' },
  });
  const { app, done, click } = await mount('DELETE');
  await click('.QUERY');
  expect(done).not.toHaveBeenCalled();
  expect(calls.read).toHaveBeenCalledTimes(2);
  expect(calls.remove).toHaveBeenCalledOnce();
  app.unmount();
});

// 审批查证使用原审批动作，不能重复签署或把原稿查询当作送审。
it('送审结果未知时只查原送审回执，不再预览或签署', async () => {
  calls.read.mockResolvedValueOnce({ comparison: { actions: ['SUBMIT'] } });
  calls.preview.mockResolvedValueOnce({ proof: '签署依据' });
  calls.change.mockRejectedValueOnce({ code: 503 });
  calls.preview.mockResolvedValueOnce({ ...original, resultAction: 'SUBMIT' });
  const { app, done } = await mount('SUBMIT');
  await vi.waitFor(() => expect(done).toHaveBeenCalledOnce());
  expect(calls.preview).toHaveBeenLastCalledWith({
    action: 'SUBMIT',
    caseId: row.caseId,
    requestId: calls.change.mock.calls[0]?.[0].requestId,
    resultOnly: true,
  });
  expect(calls.change).toHaveBeenCalledOnce();
  expect(calls.preview).toHaveBeenCalledTimes(2);
  expect(calls.read).toHaveBeenCalledOnce();
  app.unmount();
});
