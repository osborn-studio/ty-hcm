// 图 17 通过代录页面检查获权展示与保存，不触及浏览器存储。
import { createApp } from 'vue';

import { expect, it, vi } from 'vitest';

import EntryProxy from './index.vue';

// 使用页面实际读取、比对和保存逻辑。
const methods = vi.hoisted(() => ({
  read: vi.fn(),
  save: vi.fn(),
  alert: vi.fn(),
}));
const api = vi.hoisted(() => ({
  usePersonnel: () => ({
    verify: {
      ReadEntryVerification: methods.read,
      SaveEntryProxy: methods.save,
    },
  }),
  personnelCommand: (send: unknown) => send,
  personnelMessage: () => '保存失败',
  personnelFailure: (error: { code: number }) => error.code,
}));
vi.mock('#/api', () => api);
vi.mock('ant-design-vue', () => ({
  notification: { success: methods.alert, info: methods.alert },
}));
vi.mock('../presentation', () => ({ label: (key: string) => key }));
vi.mock('../issue-schema', () => ({ unitText: () => '' }));

// 保留抽屉内的表单分区和操作。
vi.mock('@vben/common-ui', () => ({
  useVbenDrawer: () => [{ template: '<div><slot/></div>' }, { open: vi.fn() }],
  useVbenModal: () => [{ template: '<div/>' }, { open: vi.fn() }],
}));
vi.mock('#/views/app/personnel/shared', () => ({
  PersonnelState: { template: '<div><slot/></div>' },
  PersonnelTag: { template: '<div/>' },
  PersonnelSteps: { template: '<div/>' },
  PersonnelCompare: { template: '<div/>' },
}));
vi.mock('#/views/app/my-entry/shared', () => ({
  EntryProfile: {
    props: ['data'],
    template:
      "<button class=\"change\" @click=\"$emit('change','phone','0002')\">{{data.values.phone}} {{data.allowed}}</button>",
  },
  EntryRecognition: {
    props: ['data'],
    template: '<span>{{data.hints?.phone}}</span>',
  },
  EntryMaterials: { template: '<span/>' },
  entryLabel: (key: string) => key,
  missingEntry: () => [],
}));

// 仅模拟当前单，不注入经办人或可写范围。
async function mount(page: object) {
  methods.read.mockResolvedValue({ target: { caseId: '007' }, ...page });
  const app = createApp(EntryProxy, {
    row: { caseId: '007' },
    action: 'ENTER',
  });
  const host = document.createElement('div');
  app.component('ACard', {
    props: ['title'],
    template: '<div>{{title}}<slot/></div>',
  });
  app.component('ASpace', { template: '<div><slot/></div>' });
  app.component('AButton', { template: '<button><slot/></button>' });
  app.component('ATag', { template: '<span><slot/></span>' });
  app.component('ATextarea', { template: '<textarea />' });
  app.mount(host);
  await vi.waitFor(() => expect(host.textContent).toContain('proxyNotice'));
  return { host, app };
}

// 没有任何开放字段时不能显示空说明和写按钮。
it('无可写项或可核对项时不留空标题、不提交空动作', async () => {
  const { host, app } = await mount({});
  expect(host.textContent).not.toContain('proxyNote');
  expect(host.textContent).not.toContain('proxyFinish');
  expect(host.textContent).not.toContain('save');
  app.unmount();
});

// 可写项完全按本次读取，失败不抹掉当前输入。
it('代录按本单可写范围保存，回执失败仍保留本次输入', async () => {
  const { host, app } = await mount({
    editable: ['phone'],
    values: { phone: '0001' },
    proxyReason: 'OTHER',
    proxyDetail: '当面协助',
  });
  expect(methods.read).toHaveBeenCalledWith({
    caseId: '007',
    purpose: 'PROXY',
  });
  expect(host.textContent).toContain('当面协助');
  methods.save.mockRejectedValueOnce({ code: 400 });
  host.querySelector<HTMLButtonElement>('.change')?.click();
  const save = [...host.querySelectorAll('button')].find(
    (button) => button.textContent === 'save',
  );
  save?.click();
  await vi.waitFor(() => expect(host.textContent).toContain('保存失败'));
  expect(host.textContent).toContain('0002');
  expect(methods.save).toHaveBeenCalledWith(
    expect.objectContaining({
      updateMask: ['phone'],
      values: { phone: '0002' },
    }),
  );
  app.unmount();
});

// 最近交件时间与经办人由服务端维护，不随可写字段生成控件。
it('代录编辑只读显示上次交件时刻', async () => {
  const { host, app } = await mount({
    mode: 'PROXY',
    handler: '经办甲',
    submittedAt: '2026-12-28T01:07:00Z',
    zone: 'UTC',
    editable: ['phone'],
  });
  try {
    expect(host.textContent).toContain('经办甲');
    expect(host.textContent).toContain('2026-12-28 01:07');
    expect(host.querySelector('input[type=datetime-local]')).toBeNull();
  } finally {
    app.unmount();
  }
});
