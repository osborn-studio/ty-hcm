// 备注保存使用真实请求管理，在冲突后先核对当前版本。
import { createApp, nextTick } from 'vue';

import { expect, it, vi } from 'vitest';

import NotePanel from '../note-panel.vue';

const write = vi.hoisted(() => vi.fn()); // 合成办理
const notice = vi.hoisted(() => vi.fn()); // 用户提示
vi.mock('#/api', async () => ({
  ...(await import('../../../../../api/composables/personnel-command')),
  ...(await import('../../../../../api/composables/personnel')),
  usePersonnel: () => ({ roster: { SavePersonnelNote: write } }),
}));
vi.mock('../../shared', async () => ({
  PersonnelCompare: (await import('../../shared/personnel-compare.vue'))
    .default,
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('ant-design-vue', () => ({
  notification: { error: notice, success: notice },
}));

// 只替换平台控件，保留真实输入、请求和冲突对照。
function mount(read: () => Promise<{ note: string; noteVersion: string }>) {
  const row = { note: '旧备注', noteVersion: '1' };
  const target = { key: 'note', query: undefined };
  const app = createApp(NotePanel, { row, target, read });
  app.component('a-button', { template: '<button><slot/></button>' });
  app.component('a-space', { template: '<div><slot/></div>' });
  app.component('a-popconfirm', { template: '<div><slot/></div>' });
  app.component('a-textarea', {
    props: ['value'],
    template:
      '<textarea :value="value" @input="$emit(\'update:value\',$event.target.value)"></textarea>',
  });
  const host = document.createElement('div');
  app.mount(host);
  return { app, host };
}

// 操作精确到所选按钮，不依赖顺序。
function click(host: HTMLElement, label: string) {
  const button = [...host.querySelectorAll('button')].find(
    (item) => item.textContent === 'personnelDetail.' + label,
  );
  if (!button) throw new Error('未找到备注操作');
  button.click();
}

// 按实际编辑事件准备本次输入。
async function edit(host: HTMLElement) {
  click(host, 'edit');
  await nextTick();
  const field = host.querySelector('textarea');
  if (!field) throw new Error('未打开备注编辑');
  field.value = '我的备注';
  field.dispatchEvent(new Event('input'));
  await nextTick();
  click(host, 'save');
}

// 读取最新内容失败后也只能重读，不允许直接再次提交原版本。
it('冲突后读取失败保留输入，再次核对只发读请求', async () => {
  const read = vi
    .fn()
    .mockRejectedValueOnce({ code: 503 })
    .mockResolvedValue({ note: '他人备注', noteVersion: '2' });
  write.mockRejectedValueOnce({ code: 409 });
  const { app, host } = mount(read);
  await edit(host);
  await vi.waitFor(() => expect(read).toHaveBeenCalledOnce());
  expect(host.querySelector('textarea')?.value).toBe('我的备注');
  click(host, 'check');
  await vi.waitFor(() => expect(host.textContent).toContain('他人备注'));
  expect(host.textContent).toContain('我的备注');
  expect(write).toHaveBeenCalledOnce();
  app.unmount();
});

// 名册本身也冲突时不能在旧公司的定位上改写，保留输入供核对。
it('备注冲突又遇名单变化时说明需重选员工，原文不丢', async () => {
  const read = vi.fn().mockRejectedValueOnce({ code: 409 });
  write.mockRejectedValueOnce({ code: 409 });
  const { app, host } = mount(read);
  await edit(host);
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelDetail.changed'),
  );
  expect(host.querySelector('textarea')?.value).toBe('我的备注');
  expect(host.textContent).not.toContain('personnelDetail.save');
  app.unmount();
});
