// 图 17 通过代录页面检查获权展示与保存，不触及浏览器存储。
import { createApp } from 'vue';

import { beforeEach, expect, it, vi } from 'vitest';

import EntryProxy from './index.vue';

// 使用页面实际读取、比对和保存逻辑。
const methods = vi.hoisted(() => ({
  read: vi.fn(),
  save: vi.fn(),
  alert: vi.fn(),
  missing: vi.fn((): string[] => []),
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
  entryValue: (_: string, value?: string) => value,
  missingEntry: methods.missing,
}));
vi.mock('@vben/locales', () => import('../intake/__tests__/zh'));

// 仅模拟当前单，不注入经办人或可写范围。
async function mount(page: object, row: object = {}, action = 'ENTER') {
  methods.read.mockResolvedValue({ target: { caseId: '007' }, ...page });
  const app = createApp(EntryProxy, {
    row: { caseId: '007', ...row },
    action,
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
  const notice = action === 'WITNESS' ? 'witnessHint' : 'proxyNotice';
  await vi.waitFor(() => expect(host.textContent).toContain(notice));
  return { host, app };
}

// 按界面上的字找到按钮再按下。
function press(host: Element, name: string) {
  [...host.querySelectorAll('button')]
    .find((item) => item.textContent?.trim() === name)
    ?.click();
}

// 每条测试都从「没有缺项」开始。
beforeEach(() => {
  methods.missing.mockReturnValue([]);
  methods.save.mockReset();
});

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

// 替谁填、为什么代录写在最前面，不用往下找。
it('页头写清替谁填和代录原因', async () => {
  const { host, app } = await mount(
    { proxyReason: 'NO_LOGIN', proxyDetail: '当面协助', editable: ['phone'] },
    { employeeName: '合成填报员' },
  );
  const head = host.querySelector('.proxy-head')?.textContent ?? '';
  expect(head).toContain('正在替 合成填报员 填写入职资料');
  expect(head).toContain('NO_LOGIN');
  expect(head).toContain('当面协助');
  app.unmount();
});

// 校验给出的缺项逐条列出，点一项就定位到那一项。
it('缺项写清还差什么，不齐时不发起确认', async () => {
  methods.missing.mockReturnValue(['phone', 'BANK_CARD']);
  const { host, app } = await mount({ editable: ['phone'] });
  const left = host.querySelector('.proxy-left');
  expect(left?.textContent).toContain('还差 2 项');
  expect(left?.textContent).toContain('联系方式');
  expect(left?.textContent).toContain('照片');
  press(host, 'proxyFinish');
  await vi.waitFor(() =>
    expect(host.querySelector('[role=alert]')?.textContent).toContain(
      '还差 2 项：phone；BANK_CARD',
    ),
  );
  expect(methods.save).not.toHaveBeenCalled();
  app.unmount();
});

// 两个人同时改时先对照，选定以前没有保存和提交按钮。
it('别人先改过时并排对照，选定以前不能保存', async () => {
  const { host, app } = await mount({
    editable: ['phone'],
    values: { phone: '0001' },
  });
  host.querySelector<HTMLButtonElement>('.change')?.click();
  methods.save.mockRejectedValueOnce({ code: 409 });
  press(host, 'save');
  await vi.waitFor(() => expect(host.textContent).toContain('showComparison'));
  const names = [...host.querySelectorAll('button')].map((b) => b.textContent);
  expect(names).toContain('useLatest');
  expect(names).toContain('keepMine');
  expect(names).not.toContain('save');
  app.unmount();
});

// 当面核对逐项按下，没有总勾选。没看的原件也列出来。
it('当面核对列出没看的原件、没核对的资料和没写的说明', async () => {
  const { host, app } = await mount(
    {
      items: [{ item: 'phone', generation: 1 }],
      originals: [{ category: 'ID_FRONT', assetId: '01', edition: '1' }],
    },
    { employeeName: '合成填报员' },
    'WITNESS',
  );
  expect(host.textContent).toContain('和 合成填报员 当面核对');
  expect(host.querySelector('.proxy-left')?.textContent).toContain('还差 3 项');
  host.querySelector<HTMLElement>('button[aria-pressed=false]')?.click();
  await vi.waitFor(() =>
    expect(host.querySelector('button[aria-pressed=true]')).not.toBeNull(),
  );
  expect(host.querySelector('.proxy-left')?.textContent).toContain('还差 2 项');
  app.unmount();
});

// 同一条提示已经写在照片那一行，不再另外重复一遍。
it('照片提示只说一次，看不到那张照片时才单独列出', async () => {
  const hints = { 'bank.holder': '卡上没有姓名' };
  const shown = await mount({
    editable: ['bank.photo'],
    categories: ['BANK_CARD'],
    hints,
  });
  expect(shown.host.textContent).not.toContain('照片核对提示');
  shown.app.unmount();
  const hidden = await mount({ editable: ['phone'], hints });
  expect(hidden.host.textContent).toContain('照片核对提示');
  hidden.app.unmount();
});
