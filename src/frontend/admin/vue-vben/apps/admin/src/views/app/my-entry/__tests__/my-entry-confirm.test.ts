// 使用真实复选框验证在职员工逐项核对，避免只有文案而不能勾选。
import { createApp, nextTick } from 'vue';

import { expect, it, vi } from 'vitest';

import EntryConsent from '../entry-consent.vue';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

it('只读资料勾选后以原字段名通知父页逐项确认', async () => {
  const update = vi.fn();
  const app = createApp(EntryConsent, {
    checked: [],
    truth: false,
    open: false,
    'onUpdate:checked': update,
    busy: false,
    disabled: true,
    supplement: true,
    keysToCheck: ['bank.photo'],
  });
  app.component('a-card', { template: '<div><slot /></div>' });
  app.component('a-button', { template: '<button><slot /></button>' });
  const host = document.createElement('div');
  // 接入实际文档树，等待每一项在复选框组完成注册。
  document.body.append(host);
  app.mount(host);
  await nextTick();
  host.querySelector<HTMLInputElement>('input[type=checkbox]')?.click();
  await nextTick();
  expect(update).toHaveBeenCalledWith(['bank.photo']);
  app.unmount();
  host.remove();
});
