// 挂载真实共用组件，核对已获权内容、缺项定位和识别提醒。
import { createApp } from 'vue';

import { expect, it, vi } from 'vitest';

import { materialUpload } from '#/api';

import EntryMaterials from '../shared/entry-materials.vue';
import EntryProfile from '../shared/entry-profile.vue';
import EntryRecognition from '../shared/entry-recognition.vue';

// 只替换原件查看和传输，不产生文件和网络请求。
vi.mock('#/views/app/personnel/shared', () => ({
  PersonnelPhoto: { template: '<button>查看</button>' },
}));
vi.mock('#/api', () => ({
  materialUpload: vi.fn(),
  onPersonnelClear: vi.fn(),
  personnelFailure: vi.fn(),
  personnelMessage: vi.fn(),
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('ant-design-vue', () => ({
  Button: { template: '<button><slot /></button>' },
  Checkbox: { template: '<label><slot /></label>' },
  Modal: { template: '<div><slot /></div>' },
}));

// 按钮和输入框套用工作台的注册名。
function mount(app: ReturnType<typeof createApp>) {
  app.component('a-button', { template: '<button><slot /></button>' });
  app.component('a-input', { template: '<input />' });
  app.component('a-select', { template: '<select />' });
  const root = document.createElement('div');
  app.mount(root);
  return root;
}

it('补交仅开放手机号，未获权银行卡区域整块不渲染', () => {
  const data = {
    values: { name: '虚构甲' },
    allowed: ['phone'],
    reasons: { phone: '请重填' },
  };
  const app = createApp(EntryProfile, { data });
  const root = mount(app);
  expect(root.querySelectorAll('input')).toHaveLength(1);
  expect(root.querySelector('[data-entry="phone"] input')).toBeTruthy();
  expect(root.textContent).toContain('请重填');
  expect(root.textContent).not.toContain('myEntry.bank');
  app.unmount();
});

it('合件只提供一个证件上传入口，不展示原文件名、空识别列和查看按钮', () => {
  const data = {
    allowed: ['identity.photo'],
    values: { 'identity.kind': 'CN_ID' },
    uploaded: ['ID_BOTH'],
    both: true,
  };
  const app = createApp(EntryMaterials, { data, send: vi.fn() });
  const root = mount(app);
  expect(root.querySelectorAll('ul > li')).toHaveLength(1);
  expect(root.querySelectorAll('input[type=file]')).toHaveLength(1);
  expect(root.textContent).toContain('myEntry.ID_BOTH 1');
  expect(root.textContent).not.toMatch(/\.png|\.jpg|myEntry.recognition|查看/);
  app.unmount();
});

it('没有识别时完全隐藏，有提示时保留可正常提交的说明', () => {
  const data = { values: { name: '虚构乙' }, allowed: ['name'] };
  const empty = createApp(EntryRecognition, { data });
  expect(mount(empty).textContent).toBe('');
  empty.unmount();
  const app = createApp(EntryRecognition, {
    data: { ...data, hints: { name: '请核对' } },
  });
  const root = mount(app);
  expect(root.textContent).toContain('请核对');
  expect(root.textContent).toContain('myEntry.advisory');
  app.unmount();
});

// 一份传着的时候，其他几份等它传完，免得互相打断。
it('正在传一份时其他几份先停用，传完再放开', async () => {
  const data = { values: {}, allowed: ['bank.photo', 'registration'] };
  const app = createApp(EntryMaterials, { data, send: vi.fn() });
  const root = mount(app);
  const rows = [...root.querySelectorAll('li')];
  expect(rows.map((row) => row.dataset.entry)).toEqual([
    'BANK_CARD',
    'REGISTRATION',
  ]);
  const other = rows[1]?.querySelector('button');
  expect(other?.disabled).toBe(false);
  let finish: () => void = () => {};
  vi.mocked(materialUpload).mockReturnValueOnce({
    cancel: vi.fn(),
    resume: () =>
      new Promise((done) => (finish = () => done({ assetId: '1' }))),
  } as never);
  const input = rows[0]?.querySelector('input');
  Object.defineProperty(input, 'files', {
    value: { item: () => new File(['虚构'], '照片.png') },
  });
  input?.dispatchEvent(new Event('change'));
  await vi.waitFor(() => expect(other?.disabled).toBe(true));
  finish();
  await vi.waitFor(() => expect(other?.disabled).toBe(false));
  app.unmount();
});

it('填错和没填分别说明，读屏进入输入框时能读到', () => {
  const data = { values: { phone: '12' }, allowed: ['phone', 'bank.number'] };
  const app = createApp(EntryProfile, {
    data,
    errors: ['bank.number'],
    mistakes: { phone: '位数不对' },
  });
  const root = mount(app);
  const input = root.querySelector('[data-entry="phone"] input');
  const hint = input?.getAttribute('aria-describedby');
  expect(root.querySelector(`[id="${hint}"]`)?.textContent).toContain(
    '位数不对',
  );
  expect(
    root.querySelector('[data-entry="bank.number"]')?.textContent,
  ).toContain('osMine.blank');
  app.unmount();
});
