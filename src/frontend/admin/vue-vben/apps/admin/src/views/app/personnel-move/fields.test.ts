// 图43调薪表单：变动前工资默认遮住，不点「查看」也能填新工资。
import { createApp, reactive } from 'vue';

import { beforeEach, expect, it, vi } from 'vitest';

import Fields from './fields.vue';
import { build } from './intent';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/api', () => ({
  personnelLabel: (_group: string, key: string) => key,
}));
vi.mock('../personnel/shared', async () => {
  const masked = await import('../personnel/shared/personnel-masked.vue');
  return { PersonnelMasked: masked.default };
});
// 变动前的各项用真实的资料栏，按项目名取内容。
const row = (host: HTMLElement, label: string) =>
  [...host.querySelectorAll('dl > div')].find(
    (item) => item.querySelector('dt')?.textContent === label,
  );
vi.mock('./seats.vue', () => ({ default: { template: '<i/>' } }));
vi.mock('./targets.vue', () => ({ default: { template: '<i/>' } }));
// 表单外壳只保留名称和插槽，输入框用真实输入事件。
vi.mock('ant-design-vue', () => {
  const slot = { template: '<div><slot/></div>' };
  return {
    DatePicker: slot,
    Form: slot,
    FormItem: {
      props: ['label'],
      template: '<div :data-label="label">{{label}}<slot/></div>',
    },
  };
});

// 有调薪权限的虚构员工，工资只有遮住的一项。
const draft = {
  employee: {
    key: 'k',
    employmentNo: '0009',
    employmentVersion: '1',
    actions: ['pay_change'],
    actionObjects: { pay_change: 'a' },
    fields: { company: 'c', status: 'REGULAR' },
    masked: { salary: '' } as Record<string, string>,
    salaryUnit: 'MONTH',
    currency: 'CNY',
  },
  kind: 'PAY' as const,
  day: '2027-01-02',
  today: '2027-01-01',
  reason: '按约定调整',
  amount: '',
};
const read = vi.fn(async () => '6300.00');
beforeEach(() => read.mockClear());

// 全局控件按最小结构注册。
function mount(extra: object = {}, props: object = {}) {
  const model = reactive({ ...structuredClone(draft), ...extra });
  const guard = { version: 'v1', check: async () => 'v1' };
  const app = createApp(Fields, {
    modelValue: model,
    reveal: { read, guard },
    ...props,
  });
  app.component('a-button', { template: '<button><slot/></button>' });
  app.component('a-input', {
    props: ['value'],
    emits: ['update:value'],
    template:
      '<input class="amount" :value="value" @input="$emit(\'update:value\', $event.target.value)"/>',
  });
  for (const name of ['a-select', 'a-textarea'])
    app.component(name, { template: '<div><slot/></div>' });
  const host = document.createElement('div');
  app.mount(host);
  const before = () => row(host, 'personnelMove.salary')?.textContent;
  return { app, before, host, model };
}

it('不点「查看」也能填新工资并组成申请，申请里没有原工资', () => {
  const { app, before, host, model } = mount();
  expect(before()).toContain('••••••');
  expect(before()).toContain('personnelDetail.yuan/personnelDetail.month');
  const input = host.querySelector<HTMLInputElement>('.amount');
  if (!input) throw new Error('缺少新工资输入框');
  input.value = '7000.00';
  input.dispatchEvent(new Event('input'));
  expect(build(model).move).toMatchObject({ kind: 'PAY', amount: '7000.00' });
  expect(JSON.stringify(build(model))).not.toMatch(/•|6300/);
  expect(read).not.toHaveBeenCalled();
  app.unmount();
});

it('点了才看到变动前工资，换人后重新遮住', async () => {
  const { app, before, host, model } = mount();
  host.querySelector<HTMLButtonElement>('button[aria-label]')?.click();
  await vi.waitFor(() => expect(before()).toContain('6300.00'));
  expect(read).toHaveBeenCalledOnce();
  model.employee.key = 'other';
  await vi.waitFor(() => expect(before()).not.toContain('6300.00'));
  expect(before()).toContain('••••••');
  app.unmount();
});

it('没有定位时只显示遮住的样子，草稿已另行读到的工资照旧显示', () => {
  const plain = mount({}, { reveal: undefined });
  expect(plain.before()).toContain('••••••');
  expect(plain.host.querySelector('button[aria-label]')).toBeNull();
  plain.app.unmount();
  const employee = { ...draft.employee, salary: '5900.00' };
  const resumed = mount({ employee }, { reveal: undefined });
  expect(resumed.before()).toContain('5900.00');
  expect(resumed.before()).not.toContain('•');
  resumed.app.unmount();
});

it('没有工资权限时不出现工资栏，也不能夹带新工资', () => {
  const employee = { ...draft.employee, masked: {} };
  const { app, before, host } = mount({ employee, amount: '7000.00' });
  expect(before()).toBeUndefined();
  expect(host.querySelector('.amount')).toBeNull();
  expect(() => build({ ...draft, employee, amount: '7000.00' })).toThrow();
  app.unmount();
});
