// 账号编辑器只维护受控草稿，字段校验、清洗和提交由父组件负责。
import type { AccountAction, AccountFields } from '../account-form';

import type { VbenFormSchema } from '#/adapter/form';

import { randomBytes } from 'node:crypto';

import { defineComponent, h } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { Button } from 'ant-design-vue';
import { expect, it, vi } from 'vitest';

import AccountEditor from '../account-editor.vue';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

const formState = vi.hoisted(() => ({
  /** 当前表单公共参数。 */
  commonProps: {} as VbenFormSchema['componentProps'],
  /** 当前动作显示的字段。 */
  schema: [] as VbenFormSchema[],
  /** 测试表单中的当前草稿。 */
  values: {} as Record<string, string>,
}));

/** 计算静态或动态表单参数。 */
function resolveProps(props: VbenFormSchema['componentProps']) {
  if (typeof props === 'function') return props(formState.values, {} as never);
  return props ?? {};
}

/** 把原生输入事件写回测试草稿。 */
function updateValue(fieldName: string, event: Event) {
  const target = event.target as HTMLInputElement | HTMLSelectElement;
  formState.values[fieldName] = target.value;
}

/** 渲染一个受控人员选项。 */
function renderOption(option: { label: string; value: string }) {
  return h('option', { key: option.value, value: option.value }, option.label);
}

/** 渲染只允许选择既定人员键的下拉框。 */
function renderSelect(field: VbenFormSchema, props: Record<string, unknown>) {
  const options = (props.options ?? []) as { label: string; value: string }[];
  return h(
    'select',
    {
      'data-field': field.fieldName,
      'data-show-search': String(props.showSearch),
      disabled: Boolean(props.disabled),
      onChange: (event: Event) => updateValue(field.fieldName, event),
      value: formState.values[field.fieldName] ?? '',
    },
    [
      h('option', { value: '' }, ''),
      ...options.map((option) => renderOption(option)),
    ],
  );
}

/** 按 VbenForm 注册名渲染对应的原生交互替身。 */
function renderControl(field: VbenFormSchema) {
  const props = {
    ...resolveProps(formState.commonProps),
    ...resolveProps(field.componentProps),
  };
  // 下拉框单独渲染，避免把人员键退化为自由文本。
  if (field.component === 'Select') return renderSelect(field, props);
  const control = {
    autocomplete: props.autocomplete,
    'data-field': field.fieldName,
    disabled: Boolean(props.disabled),
    onInput: (event: Event) => updateValue(field.fieldName, event),
    value: formState.values[field.fieldName] ?? '',
  };
  // 原因使用多行文本，其余字段使用单行输入。
  if (field.component === 'Textarea') return h('textarea', control);
  return h('input', {
    ...control,
    type: field.component === 'InputPassword' ? 'password' : 'text',
  });
}

/** 渲染带国际化标签的表单项。 */
function renderField(field: VbenFormSchema) {
  return h('label', { key: field.fieldName }, [
    field.label,
    renderControl(field),
  ]);
}

/** 用轻量 VbenForm 替身保留真实输入、选择和按钮交互。 */
function createForm(options: {
  commonConfig?: { componentProps?: VbenFormSchema['componentProps'] };
  schema: VbenFormSchema[];
}) {
  formState.schema = options.schema;
  formState.commonProps = options.commonConfig?.componentProps ?? {};
  formState.values = {};
  // 每个可见字段从父级草稿提供的默认值开始编辑。
  for (const field of options.schema) {
    formState.values[field.fieldName] = field.defaultValue ?? '';
  }
  const Form = defineComponent(() => {
    return () =>
      h(
        'div',
        formState.schema.map((field) => renderField(field)),
      );
  });
  return [Form, { getValues: async () => ({ ...formState.values }) }] as const;
}

vi.mock('#/adapter/form', () => ({ useVbenForm: createForm }));

/** 提供不含持久化凭据的空白草稿。 */
function emptyFields(): AccountFields {
  return {
    password: '',
    personKey: '',
    realname: '',
    reason: '',
    username: '',
  };
}

/** 挂载指定动作的编辑器，测试之间不共享草稿。 */
function mountEditor(
  action: AccountAction,
  overrides: Record<string, unknown> = {},
) {
  return mount(AccountEditor, {
    global: { components: { AButton: Button } },
    props: {
      action,
      initial: emptyFields(),
      pending: false,
      people: [
        { label: '合成人员甲', value: 'person-a' },
        { label: '合成人员乙', value: 'person-b' },
      ],
      ...overrides,
    },
  });
}

/** 读取当前显示的字段顺序。 */
function fieldNames(view: ReturnType<typeof mount>) {
  return view
    .findAll('[data-field]')
    .map((field) => field.attributes('data-field'));
}

// 新建账号需要完整登录资料，口令只存在于当前受控输入中。
it('新建显示账号、姓名、口令和原因并回显父级草稿', () => {
  const password = randomBytes(12).toString('hex');
  const initial = {
    ...emptyFields(),
    password,
    realname: '合成姓名',
    username: 'synthetic-user',
  };
  const view = mountEditor('CREATE', { initial });
  expect(fieldNames(view)).toEqual([
    'username',
    'realname',
    'password',
    'reason',
  ]);
  expect(
    view.get<HTMLInputElement>('[data-field="username"]').element.value,
  ).toBe(initial.username);
  expect(
    view.get<HTMLInputElement>('[data-field="realname"]').element.value,
  ).toBe(initial.realname);
  expect(view.get('[data-field="password"]').attributes()).toMatchObject({
    autocomplete: 'new-password',
    type: 'password',
  });
  expect(view.text()).toContain('hcm.account.username');
  expect(view.text()).toContain('hcm.account.realname');
  expect(view.text()).toContain('hcm.account.reason');
  view.unmount();
});

// 关联与换绑共用人员目录，只能搜索并选择稳定人员键。
it.each(['BIND', 'REBIND'] as const)('%s 使用可搜索人员下拉框', (action) => {
  const view = mountEditor(action);
  expect(fieldNames(view)).toEqual(['personKey', 'reason']);
  const person = view.get('[data-field="personKey"]');
  expect(person.element.tagName).toBe('SELECT');
  expect(person.attributes('data-show-search')).toBe('true');
  expect(
    person.findAll('option').map((option) => option.attributes('value')),
  ).toEqual(['', 'person-a', 'person-b']);
  expect(view.find('[data-field="username"]').exists()).toBe(false);
  // 表单组件不合并函数形式的公共参数，宽度要写在字段上，否则只剩箭头那么宽。
  expect(formState.schema[0]?.componentProps).toMatchObject({
    class: 'w-full',
  });
  view.unmount();
});

// 状态变更和解绑不展示无关登录资料或人员字段。
it.each(['DISABLE', 'ENABLE', 'UNBIND'] as const)('%s 只显示原因', (action) => {
  const view = mountEditor(action);
  expect(fieldNames(view)).toEqual(['reason']);
  expect(view.text()).toContain('hcm.account.reason');
  view.unmount();
});

// 预览携带完整字段形状和当前原值，清洗及校验留给父组件。
it('预览发出完整当前草稿且不在编辑器内清洗', async () => {
  const password = ` ${randomBytes(12).toString('hex')} `;
  const view = mountEditor('CREATE');
  await view.get('[data-field="username"]').setValue(' synthetic-user ');
  await view.get('[data-field="realname"]').setValue(' 合成姓名 ');
  await view.get('[data-field="password"]').setValue(password);
  await view.get('[data-field="reason"]').setValue(' 合成原因 ');
  await view.get('[data-action="preview"]').trigger('click');
  await flushPromises();
  expect(view.emitted('preview')).toEqual([
    [
      {
        password,
        personKey: '',
        realname: ' 合成姓名 ',
        reason: ' 合成原因 ',
        username: ' synthetic-user ',
      },
    ],
  ]);
  expect(view.get('[data-action="preview"]').text()).toBe(
    'hcm.account.preview',
  );
  view.unmount();
});

// 取消只通知父组件，不附带草稿也不触发预览。
it('取消无参数且不触发预览', async () => {
  const view = mountEditor('BIND');
  await view.get('[data-action="cancel"]').trigger('click');
  expect(view.emitted('cancel')).toEqual([[]]);
  expect(view.emitted('preview')).toBeUndefined();
  expect(view.get('[data-action="cancel"]').text()).toBe('hcm.account.cancel');
  view.unmount();
});

// 等待期间锁定所有交互，已经发出的预览不能重复触发。
it('等待时禁用字段和按钮并阻止重复预览', async () => {
  const view = mountEditor('CREATE');
  await view.get('[data-action="preview"]').trigger('click');
  await flushPromises();
  await view.setProps({ pending: true });
  const controls = view.findAll<
    HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement
  >('[data-field]');
  expect(controls.every((field) => field.element.disabled)).toBe(true);
  expect(
    view.get<HTMLButtonElement>('[data-action="preview"]').element.disabled,
  ).toBe(true);
  expect(
    view.get<HTMLButtonElement>('[data-action="cancel"]').element.disabled,
  ).toBe(true);
  await view.get('[data-action="preview"]').trigger('click');
  await view.get('[data-action="cancel"]').trigger('click');
  await flushPromises();
  expect(view.emitted('preview')).toHaveLength(1);
  expect(view.emitted('cancel')).toBeUndefined();
  view.unmount();
});
