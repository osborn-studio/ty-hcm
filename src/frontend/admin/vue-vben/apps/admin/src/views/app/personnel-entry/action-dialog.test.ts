// 图 12 通过实际弹窗测试预览、二次确认、网络失联和同号核对。
import { createApp, nextTick } from 'vue';

import { expect, it, vi } from 'vitest';

import EntryAction from './entry-action.vue';

const methods = vi.hoisted(() => ({
  preview: vi.fn(),
  commit: vi.fn(),
  message: vi.fn(),
  modal: vi.fn(),
  reason: vi.fn(),
}));
vi.mock('ant-design-vue', () => ({ notification: { success: methods.message, error: methods.message } }));
vi.mock('./presentation', () => ({ label: (key: string) => key }));
vi.mock('./issue-schema', () => ({ proxyFields: () => [] }));
vi.mock('./entry-fields.vue', () => ({ default: { template: '<div />' } }));
// 捕获原页面交给共用弹窗的回调。
vi.mock('@vben/common-ui', () => ({
  useVbenModal: (options: object) => {
    methods.modal(options);
    return [{ template: '<div><slot /></div>' }, { open: vi.fn(), close: vi.fn() }];
  },
}));
vi.mock('#/views/app/personnel/shared', () => ({
  PersonnelReason: {
    props: ['save', 'title', 'consequence'],
    template: '<div>{{title}} {{consequence}}</div>',
    mounted(this: { save: unknown }) {
      methods.reason(this.save);
    },
    methods: {
      open() {
        return true;
      },
      close() {
        return true;
      },
    },
  },
}));
// 业务方法由实际弹窗选择，读回使用同一请求号。
const mocks = vi.hoisted(() => ({
  usePersonnel: () => ({
    entry: {},
    verify: {},
    approval: { PreviewPersonnelApproval: methods.preview, ChangePersonnelApproval: methods.commit },
  }),
  personnelCommand: (send: (request: object) => Promise<unknown>) => (request: object) =>
    send({ ...request, requestId: '同号' }),
  personnelFailure: (error: { code: number }) => error.code,
  personnelMessage: () => '失败',
}));
vi.mock('#/api', () => mocks);
vi.mock('../../../api', () => mocks);

// 使用仅有行版本的授权单据，不传证件等资料。
function mount() {
  const row = { caseId: '90071992547409999', revisionNo: '1', version: '8' };
  const done = vi.fn();
  const app = createApp(EntryAction, { action: 'CANCEL', row, onDone: done });
  const host = document.createElement('div');
  app.mount(host);
  const save = methods.reason.mock.calls[0]?.[0] as (reason: string) => Promise<void>;
  return { app, host, done, save };
}

// 切换到只核对弹窗，不再预览或编辑原因。
it('取消先说明不可恢复，回执不明后核对相同的签署内容', async () => {
  methods.preview.mockResolvedValue({ proof: '签署' });
  methods.commit.mockRejectedValueOnce({ code: 503 }).mockResolvedValue({ state: 'CANCELLED' });
  const page = mount();
  expect(page.host.textContent).toContain('cancelHint');
  expect(methods.commit).not.toHaveBeenCalled();
  await page.save('岗位关闭');
  await nextTick();
  expect(page.done).not.toHaveBeenCalled();
  expect(page.host.textContent).toContain('checkResult');
  await methods.modal.mock.calls[0]?.[0].onConfirm();
  expect(methods.preview).toHaveBeenCalledTimes(1);
  expect(methods.commit.mock.calls[1]).toEqual(methods.commit.mock.calls[0]);
  expect(page.done).toHaveBeenCalledOnce();
  page.app.unmount();
});
