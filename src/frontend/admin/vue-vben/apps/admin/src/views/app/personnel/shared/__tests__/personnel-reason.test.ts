// 使用框架表单与弹窗的事件契约，模拟必填、保存失败和再次确认。
import { createApp } from 'vue';

import { expect, it, vi } from 'vitest';

import { clearPersonnel } from '../../../../../stores/personnel';
import PersonnelReason from '../personnel-reason.vue';

// 合成弹窗和表单，只替换框架入口。
const form = vi.hoisted(() => ({
  validate: vi.fn(),
  getValues: vi.fn(),
  resetForm: vi.fn(),
}));
const modal = vi.hoisted(() => ({
  open: vi.fn(),
  close: vi.fn(),
  setState: vi.fn(),
}));
// 捕获实际配置以触发框架确认动作。
const config = vi.hoisted(() => vi.fn());
vi.mock('../../../../../adapter/form', () => ({
  useVbenForm: (props: object) => {
    config('form', props);
    return [{ template: '<form />' }, form];
  },
}));
vi.mock('@vben/common-ui', () => ({
  useVbenModal: (props: object) => {
    config('modal', props);
    return [{ template: '<div><slot /></div>' }, modal];
  },
}));
// 保留真实清场行为。
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('ant-design-vue', () => ({ notification: { error: vi.fn() } }));
vi.mock('../../../../../api', async () => ({
  ...(await import('../../../../../stores/personnel')),
  personnelMessage: () => '重试',
}));

// 默认必填，拒绝空白，提交前明确告知影响。
function mount() {
  const save = vi
    .fn()
    .mockRejectedValueOnce({ code: 409 })
    .mockResolvedValue(undefined);
  const app = createApp(PersonnelReason, {
    title: '退回',
    consequence: '请员工重新填写',
    save,
  });
  // 通过弹窗暴露的方法打开。
  const host = document.createElement('div');
  const dialog = app.mount(host) as unknown as { open: () => void };
  dialog.open();
  expect(host.textContent).toContain('请员工重新填写');
  return { save, app, confirm: confirmAction() };
}

// 表单必须使用注册名和内置校验。
function confirmAction() {
  const schema = config.mock.calls.find(([name]) => name === 'form')?.[1]
    .schema;
  expect(schema[0]).toMatchObject({ component: 'Textarea', rules: 'required' });
  return config.mock.calls.find(([name]) => name === 'modal')?.[1].onConfirm;
}

// 失败时保持草稿，连点不重复送出，失权必须清场。
it('弹窗只在保存成功或失权时清空并关闭', async () => {
  const { save, app, confirm } = mount();
  form.validate.mockResolvedValue({ valid: true });
  form.getValues
    .mockResolvedValueOnce({ reason: '  ' })
    .mockResolvedValue({ reason: '核实' });
  await confirm();
  expect(save).not.toHaveBeenCalled();
  // 并发确认只有一次保存，拒绝时仍保留弹窗。
  await Promise.all([confirm(), confirm()]);
  expect(save).toHaveBeenCalledOnce();
  expect(save).toHaveBeenCalledWith('核实');
  expect(modal.close).not.toHaveBeenCalled();
  await confirm();
  expect(modal.close).toHaveBeenCalledOnce();
  clearPersonnel();
  expect(form.resetForm).toHaveBeenCalled();
  app.unmount();
});
