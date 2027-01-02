// 批量导入三步走：选文件、看检查结果、确认。文字和出错提示沿用原来的。
import { createApp } from 'vue';

import { beforeEach, expect, it, vi } from 'vitest';

import Intake from './index.vue';

// 只替换接口、弹层外壳和表单，步骤和出错处理用页面自己的。
const api = vi.hoisted(() => ({
  TemplateIntake: vi.fn(),
  BeginIntake: vi.fn(),
  PartIntake: vi.fn(),
  PreviewIntake: vi.fn(),
  ConfirmIntake: vi.fn(),
}));
vi.mock('#/api', () => ({
  personnelCommand: (send: unknown) => send,
  personnelFailure: (error: { code?: number }) => error.code ?? 'network',
  personnelGuard: () => () => undefined,
  personnelMessage: () => '没有读到',
  personnelPaging: (value: object) => value,
  usePersonnel: () => ({
    approval: { PersonnelApprovalDesk: async () => ({ zone: 'UTC' }) },
    entry: api,
  }),
}));
vi.mock('@vben/locales', () => import('./__tests__/zh'));
vi.mock('ant-design-vue', () => ({ notification: { error: vi.fn() } }));
vi.mock('#/adapter/form', () => ({
  useVbenForm: () => [{ template: '<div/>' }, {}],
}));

// 弹窗按打开和关闭显示，标题与底部按钮照常渲染。
vi.mock('@vben/common-ui', async () => {
  const { h, ref } = await import('vue');
  const shell = (open: { value: boolean }) => (_: object, context: any) =>
    open.value
      ? h('section', [
          h('header', String(context.attrs.title)),
          context.slots.default?.(),
          h('footer', context.slots.footer?.()),
        ])
      : undefined;
  const use = () => {
    const open = ref(false);
    const control = {
      close: () => (open.value = false),
      open: () => (open.value = true),
    };
    return [shell(open), control];
  };
  return { useVbenDrawer: use, useVbenModal: use };
});
vi.mock('#/views/app/personnel/shared', async () => {
  const { h } = await import('vue');
  return {
    PersonnelState: (_: object, { slots }: any) => h('div', slots.default?.()),
    PersonnelSteps: (_: object, { attrs }: any) =>
      h('ol', { 'data-current': attrs.current }, attrs.steps.join('、')),
  };
});

// 上传区换成一个按钮，按下就交出一份虚构文件。
vi.mock('./sheet-upload.vue', async () => {
  const { h } = await import('vue');
  const file = new File(['无效'], '名单.xlsx');
  return {
    default: (_: object, { emit }: any) =>
      h(
        'button',
        { onClick: () => emit('file', file) },
        '点击或把文件拖到这里',
      ),
  };
});

// 打开面板并等可选门店读回来。
async function mount() {
  const host = document.createElement('div');
  const app = createApp(Intake);
  app.component('AButton', { template: '<button><slot/></button>' });
  app.component('APopconfirm', { template: '<div><slot/></div>' });
  app.mount(host);
  await vi.waitFor(() => expect(host.textContent).toContain('一店'));
  return { app, host };
}

// 按界面上的字找按钮。
function press(host: Element, name: string) {
  [...host.querySelectorAll('button')]
    .find((item) => item.textContent?.trim() === name)
    ?.click();
}

// 每条测试都只有一家受理门店。
beforeEach(() => {
  api.TemplateIntake.mockResolvedValue({
    options: [
      { objectId: '01', templateKey: 'T1', kind: 'ENTRY', storeName: '一店' },
    ],
  });
});

// 步骤条只有三步，选文件里先下载模板，有模板的直接上传。
it('三步走，第一步可以下载模板也可以直接选文件', async () => {
  const { app, host } = await mount();
  const steps = host.querySelector('ol');
  expect(steps?.textContent).toBe('选文件、看检查结果、确认');
  expect(steps?.dataset.current).toBe('0');
  press(host, '已有模板，上传文件');
  await vi.waitFor(() =>
    expect(host.textContent).toContain('点击或把文件拖到这里'),
  );
  expect(host.querySelector('ol')?.dataset.current).toBe('0');
  app.unmount();
});

// 文件不合格时说明没有导入任何人，只给重新上传。
it('不能导入的文件说明原因，没有导入任何人', async () => {
  const { app, host } = await mount();
  press(host, '已有模板，上传文件');
  await vi.waitFor(() =>
    expect(host.textContent).toContain('点击或把文件拖到这里'),
  );
  press(host, '点击或把文件拖到这里');
  await vi.waitFor(() =>
    expect(host.textContent).toContain('没有导入任何人。'),
  );
  expect(host.textContent).toContain('这个文件不能导入');
  expect(host.textContent).toContain('重新上传');
  expect(host.textContent).not.toContain('继续上传');
  app.unmount();
});
