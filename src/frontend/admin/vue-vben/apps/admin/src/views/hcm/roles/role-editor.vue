<script lang="ts" setup>
import type { RoleAction } from './role-form';

// 操作分为表单校验、影响预览和确认三个阶段。
import type { VbenFormSchema } from '#/adapter/form';
import type { HcmRole, HcmRoleImpact } from '#/api';

import { computed, onBeforeUnmount, ref } from 'vue';

import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useHcmRoles } from '#/api';
import { OsNotice } from '#/components/os';

import { roleChanges } from './role-changes';
import { checkForm, cleanFields, validImpact } from './role-form';
import RoleImpact from './role-impact.vue';
import { makeChange, reviewChange, reviewExpired } from './role-session';

const props = defineProps<{
  /** 操作类别。 */
  action: RoleAction;
  /** 创建时不传原角色。 */
  row?: HcmRole;
}>();
const emit = defineEmits(['cancel', 'denied', 'saved']);

const { change, preview } = useHcmRoles();
const pending = computed(
  () => preview.isPending.value || change.isPending.value,
);
const review = ref<ReturnType<typeof reviewChange>>();
const impact = ref<HcmRoleImpact>();
const failure = ref('');
const editable = props.action === 'CREATE' || props.action === 'EDIT';
const requiredReason = props.action === 'DISABLE' || props.action === 'ARCHIVE';
let active = true;

// 启停及归档时不提供更改角色信息的入口。
const details: VbenFormSchema[] = [
  {
    component: 'Input',
    fieldName: 'name',
    label: $t('hcm.role.name'),
    componentProps: { placeholder: $t('hcm.role.nameHint') },
    defaultValue: props.row?.name ?? '',
    rules: 'required',
  },
  {
    component: 'Textarea',
    fieldName: 'description',
    label: $t('hcm.role.description'),
    componentProps: { placeholder: $t('hcm.role.descriptionHint'), rows: 4 },
    defaultValue: props.row?.description ?? '',
    rules: 'required',
  },
];

const [Form, form] = useVbenForm({
  layout: 'vertical',
  showDefaultActions: false,
  schema: [
    ...(editable ? details : []),
    {
      component: 'Textarea',
      fieldName: 'reason',
      label: $t('hcm.role.reason'),
      componentProps: {
        rows: 3,
        placeholder: $t(
          requiredReason ? 'hcm.role.reasonHint' : 'hcm.role.optional',
        ),
      },
      rules: requiredReason ? 'required' : undefined,
    },
  ],
});

/** 修改之前销毁预览。 */
function back() {
  failure.value = '';
  review.value = undefined;
  impact.value = undefined;
}

/** 无权时清理页面。响应丢失时保留已预览命令供原键重试。 */
function failed(error: unknown) {
  if (!active) return;
  const code = Number((error as { code?: number })?.code);
  if (code === 401 || code === 403 || code === 404) {
    emit('denied', code);
    return;
  }
  if (code === 409 || code === 400) back();
  failure.value = code === 409 ? 'hcm.role.stale' : 'hcm.role.failed';
}

/** 仅表单校验通过后发起影响预览。 */
async function showImpact() {
  if (pending.value) return;
  const { valid } = await form.validate();
  if (!valid || !active || pending.value) return;
  const fields = cleanFields(await form.getValues());
  const invalid = checkForm(props.action, fields);
  if (invalid) {
    failure.value = `hcm.error.${invalid}`;
    return;
  }
  const input = makeChange(props.action, fields, props.row);
  failure.value = '';
  try {
    const result = await preview.mutateAsync(input);
    if (!active) return;
    impact.value = result;
    review.value = reviewChange(input, result.guardVersion ?? '');
  } catch (error) {
    failed(error);
  }
}

/** 只接收当前预览的确认，过期后不允许沿用旧快照。 */
async function confirm() {
  if (pending.value || !impact.value || !review.value) return;
  if (!validImpact(props.action, impact.value)) return;
  if (reviewExpired(review.value)) {
    failed({ code: 409 });
    return;
  }
  try {
    await change.mutateAsync(review.value.command);
    if (!active) return;
    notification.success({
      message: $t(
        props.action === 'CREATE' ? 'hcm.role.savedDraft' : 'hcm.role.saved',
      ),
    });
    emit('saved');
  } catch (error) {
    failed(error);
  }
}

// 被关闭的编辑器不再接收早先的请求结果。
onBeforeUnmount(() => {
  active = false;
});
</script>

<template>
  <div class="role-editor">
    <OsNotice v-if="failure" kind="bad">{{ $t(failure) }}</OsNotice>
    <!-- 预览时只隐藏表单，返回修改不丢已填内容。 -->
    <div v-show="!impact">
      <p v-if="!editable">{{ row?.name }}</p>
      <Form />
      <div class="role-editor-actions">
        <a-button :disabled="pending" @click="emit('cancel')">
          {{ $t('hcm.role.cancel') }}
        </a-button>
        <a-button type="primary" :loading="pending" @click="showImpact">
          {{ $t('hcm.role.next') }}
        </a-button>
      </div>
    </div>
    <RoleImpact
      v-if="impact"
      :action="action"
      :changes="roleChanges(action, row, impact.row)"
      :name="impact.row?.name || row?.name || ''"
      :impact="impact"
      :pending="pending"
      @back="back"
      @cancel="emit('cancel')"
      @confirm="confirm"
    />
  </div>
</template>

<style scoped>
.role-editor {
  display: grid;
  gap: var(--os-s4);
  font-size: var(--os-t-md);
  line-height: var(--os-lh);
}

.role-editor p {
  margin: 0 0 var(--os-s4);
  font-weight: var(--os-w-bold);
  overflow-wrap: anywhere;
}

.role-editor-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
  margin-top: var(--os-s4);
}
</style>
