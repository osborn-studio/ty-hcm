<script lang="ts" setup>
// 独立账号编辑器只维护当前动作的受控草稿，不直接访问接口。
import type { AccountAction, AccountFields } from './account-form';

import type { VbenFormSchema } from '#/adapter/form';

import { $t } from '@vben/locales';

import { useVbenForm } from '#/adapter/form';

const props = defineProps<{
  /** 当前账号操作。 */
  action: AccountAction;
  /** 父组件保存的完整草稿。 */
  initial: AccountFields;
  /** 父组件是否正在处理预览或提交。 */
  pending: boolean;
  /** 可选择的人员目录。 */
  people: { label: string; value: string }[];
}>();
const emit = defineEmits<{
  /** 取消本次编辑。 */
  cancel: [];
  /** 将完整草稿交给父组件校验和预览。 */
  preview: [fields: AccountFields];
}>();

// 新建动作只展示登录资料。
const createFields: VbenFormSchema[] = [
  {
    component: 'Input',
    fieldName: 'username',
    label: $t('hcm.account.username'),
    defaultValue: props.initial.username,
  },
  {
    component: 'Input',
    fieldName: 'realname',
    label: $t('hcm.account.realname'),
    defaultValue: props.initial.realname,
  },
  {
    component: 'InputPassword',
    fieldName: 'password',
    label: $t('hcm.account.password'),
    defaultValue: props.initial.password,
    componentProps: { autocomplete: 'new-password' },
  },
];

/** 在人员目录中按显示名称搜索，最终仍只提交选项的稳定键。 */
function filterPeople(input: string, option: { label: string }) {
  return option.label.toLowerCase().includes(input.toLowerCase());
}

// 关联与换绑只能从父组件提供的人员目录中选择。
const personField: VbenFormSchema = {
  component: 'Select',
  fieldName: 'personKey',
  label: $t('hcm.account.personKey'),
  defaultValue: props.initial.personKey,
  componentProps: {
    class: 'w-full',
    filterOption: filterPeople,
    options: props.people,
    showSearch: true,
  },
};

// 所有动作都保留原因文本域。
const reasonField: VbenFormSchema = {
  component: 'Textarea',
  fieldName: 'reason',
  label: $t('hcm.account.reason'),
  defaultValue: props.initial.reason,
  componentProps: { rows: 3 },
};

/** 等待期间禁用所有字段，保持当前草稿不变。 */
function commonProps() {
  return { class: 'w-full', disabled: props.pending };
}

// 编辑器挂载时按动作确定可见字段，后续重编由父组件重新挂载。
const binding = props.action === 'BIND' || props.action === 'REBIND';
const [Form, form] = useVbenForm({
  commonConfig: { componentProps: commonProps },
  layout: 'vertical',
  showDefaultActions: false,
  schema: [
    ...(props.action === 'CREATE' ? createFields : []),
    ...(binding ? [personField] : []),
    reasonField,
  ],
});

/** 原样收集可见字段并补齐完整字段形状，不在编辑器内校验或清洗。 */
async function showPreview() {
  // 父组件进入等待后拒绝重复预览。
  if (props.pending) return;
  const values = await form.getValues();
  emit('preview', {
    password: values.password ?? '',
    personKey: values.personKey ?? '',
    realname: values.realname ?? '',
    reason: values.reason ?? '',
    username: values.username ?? '',
  });
}
</script>

<template>
  <div>
    <Form />
    <div class="account-editor-actions">
      <a-button
        :disabled="pending"
        data-action="cancel"
        @click="emit('cancel')"
      >
        {{ $t('hcm.account.cancel') }}
      </a-button>
      <a-button
        :disabled="pending"
        :loading="pending"
        type="primary"
        data-action="preview"
        @click="showPreview"
      >
        {{ $t('hcm.account.preview') }}
      </a-button>
    </div>
  </div>
</template>

<style scoped>
.account-editor-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
  margin-top: var(--os-s4);
}
</style>
