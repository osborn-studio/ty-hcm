// 图46草稿回填时仅展示当前仍有姓名授权的负责人。
import { createApp } from 'vue';

import { expect, it, vi } from 'vitest';

import Checklist from './checklist.vue';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('ant-design-vue', () => ({ RadioGroup: { template: '<div/>' } }));

// 选择控件在当前选项失效时会回退显示原值，测试模拟相同行为。
const selector = {
  props: ['value', 'options'],
  template:
    '<span>{{ options.find(x => x.value === value)?.label || value }}</span>',
};
const handovers = [
  { title: '交还钥匙', owner: '00012', completed: true, note: '已归还' },
];
const saved = {
  lastDay: '2026-12-24',
  reason: 'OTHER',
  explanation: '已交接',
  handovers,
};

// 仅替换外部控件，保留本页表头、正文和获权选项绑定。
function render(owners: { label: string; value: string }[]) {
  const host = document.createElement('div');
  const app = createApp(Checklist, { saved, modelValue: handovers, owners });
  app.component('ACard', { template: '<div><slot/></div>' });
  app.component('AInput', { template: '<div/>' });
  app.component('AButton', { template: '<button/>' });
  app.component('APopconfirm', { template: '<div/>' });
  app.component('ASelect', selector);
  app.mount(host);
  const text = host.textContent;
  app.unmount();
  return text;
}

// 原负责人获权时仍然正常回显姓名。
it('没有姓名授权时去掉负责人列，过期候选不能显示内部编号', () => {
  expect(render([])).not.toContain('personnelExit.responsible');
  expect(render([{ value: '00011', label: '合成甲' }])).not.toContain('00012');
  expect(render([{ value: '00012', label: '合成乙' }])).toContain('合成乙');
});
