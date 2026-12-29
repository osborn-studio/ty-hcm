// 表单框架的值变动回调带防抖，立即保存必须读取控件本身的最新输入。
import { createApp, nextTick } from 'vue';

import { expect, it, vi } from 'vitest';

import EntryFields from './entry-fields.vue';

const api = vi.hoisted(() => ({
  setState: vi.fn(),
  setValues: vi.fn(),
  getValues: vi.fn(),
  validate: vi.fn(),
}));
vi.mock('#/adapter/form', () => ({
  useVbenForm: () => [{ template: '<div />' }, api],
}));

// 在防抖触发前立即点击保存，不能漏掉最后一次修改。
it('立即保存时取出最后一笔金额，其他分区变化不抹掉正在填写的值', async () => {
  const change = vi.fn();
  const schema = [{ fieldName: 'amount', component: 'Input' as const }];
  const values = { amount: '100' };
  const app = createApp(EntryFields, { values, schema, onChange: change });
  const section = app.mount(document.createElement('div')) as unknown as {
    flush: () => Promise<void>;
  };
  await nextTick();
  api.getValues.mockResolvedValue({ amount: '100.01', unknown: '不属于本区' });
  await section.flush();
  expect(change).toHaveBeenCalledWith({ amount: '100.01' });
  app.unmount();
});
