// 挂载真实共用组件，核对已获权内容、缺项定位和识别提醒。
import { createApp } from 'vue';

import { expect, it, vi } from 'vitest';

import EntryMaterials from '../shared/entry-materials.vue';
import EntryProfile from '../shared/entry-profile.vue';
import EntryRecognition from '../shared/entry-recognition.vue';

// 只替换公用传输组件，不产生文件和网络请求。
vi.mock('#/views/app/personnel/shared', () => ({
  PersonnelPhoto: { template: '<button>查看</button>' },
  PersonnelUpload: { template: '<button>上传</button>' },
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('ant-design-vue', () => ({
  Checkbox: { template: '<label><slot /></label>' },
}));

// 保留卡片内容与表头，套用工作台的注册名。
function mount(app: ReturnType<typeof createApp>) {
  for (const name of ['a-card', 'a-tag', 'a-button']) {
    app.component(name, {
      template: '<div><slot name="title"/><slot /></div>',
    });
  }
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
  expect(root.querySelectorAll('tbody tr')).toHaveLength(1);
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
