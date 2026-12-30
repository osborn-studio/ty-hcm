// 本人确认只使用一个对话框，避免两个遮罩争抢点击和焦点。
import { createApp, nextTick } from 'vue';

import { expect, it, vi } from 'vitest';

import Answer from '../entry-answer.vue';

vi.mock('@vben/locales', () => ({ $t: (k: string) => k }));
vi.mock('ant-design-vue', () => ({
  Modal: { template: '<section role="dialog"><slot/></section>' },
}));
vi.mock('../entry-review.vue', () => ({ default: { template: '<div/>' } }));
vi.mock('#/views/app/personnel/shared', () => ({
  PersonnelReason: { methods: { open: vi.fn() }, template: '<aside/>' },
}));

// 用页面现有选项模拟只选一项，异议提交仍走实际组件。
function render() {
  const answer = vi.fn().mockResolvedValue(false);
  const host = document.createElement('div');
  const data = { allowed: ['phone'], values: { phone: '合成号码' } };
  const app = createApp(Answer, {
    answer,
    actions: ['CONFIRM', 'DISPUTE'],
    busy: false,
    open: true,
    data,
  });
  app.component('a-select', {
    template:
      "<button @click=\"$emit('update:value',['phone'])\">选手机号</button>",
  });
  app.component('a-button', { template: '<button><slot/></button>' });
  app.mount(host);
  return { host, app, answer };
}
// 从有误进入说明页，空说明不可提交，失败保留原因。
it('原对话框内输入异议，失败仍能看到说明', async () => {
  const { host, app, answer } = render();
  try {
    const click = async (label: string) => {
      [...host.querySelectorAll('button')]
        .find((b) => b.textContent === label)
        ?.click();
      await nextTick();
    };
    await click('选手机号');
    await click('myEntry.dispute');
    const input = host.querySelector('section textarea');
    expect(input).toBeInstanceOf(HTMLTextAreaElement);
    await click('myEntry.disputeSubmit');
    expect(answer).not.toHaveBeenCalled();
    if (!(input instanceof HTMLTextAreaElement)) throw new Error('无输入框');
    input.value = '需更正';
    input.dispatchEvent(new Event('input'));
    await nextTick();
    await click('myEntry.disputeSubmit');
    expect(answer).toHaveBeenCalledWith(['phone'], '需更正');
    expect(input.value).toBe('需更正');
  } finally {
    app.unmount();
  }
});
