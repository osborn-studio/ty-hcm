<script setup lang="ts">
// 新建或编辑职责与启停操作分开，复制在此仅创建一个无授权草稿。
import type { DefinitionAction } from './definitions';

import type { HcmRole } from '#/api';

import { computed, onBeforeUnmount, reactive, watch } from 'vue';

import { $t, useI18n } from '@vben/locales';

import { Form, Input } from 'ant-design-vue';

import { enterpriseRoles } from '#/api/composables/enterprise-roles';
import { OsChange, OsFacts, OsNotice } from '#/components/os';
import { roleChanges } from '#/views/hcm/roles/role-changes';

import { draftChanged } from '../../directory/drawer-layer';
import { messages } from './definition-messages';
import {
  definitionChange,
  definitionError,
  verifiedImpact,
} from './definitions';
import { useReview } from './review';
import RoleReview from './role-review.vue';

const props = defineProps<{
  action: DefinitionAction;
  row?: HcmRole;
  source?: HcmRole;
}>();
const emit = defineEmits<{
  busy: [value: boolean];
  cancel: [];
  denied: [];
  dirty: [value: boolean];
  saved: [row: HcmRole];
}>();
const { t } = useI18n({ messages, useScope: 'local' });
const fields = reactive({
  name: props.row?.name ?? '',
  code: props.row?.code ?? '',
  description: props.row?.description ?? props.source?.description ?? '',
  reason: '',
});
const initialFields = { ...fields };
const editable = ['CREATE', 'EDIT'].includes(props.action);
const destructive = ['ARCHIVE', 'DELETE', 'DISABLE'].includes(props.action);
const hints = {
  CREATE: props.source ? 'copyNote' : 'draftNote',
  EDIT: '',
  ARCHIVE: 'archiveHint',
  DELETE: 'deleteHint',
  DISABLE: 'disableHint',
  ENABLE: 'enableHint',
};
const errors = {
  code: 'errorCode',
  name: 'errorName',
  description: 'errorDescription',
  reason: 'errorReason',
};

// 确认时不再读取表单，只提交预览快照。
const { busy, clear, confirm, impact, issue, preview } = useReview({
  preview: enterpriseRoles.PreviewDefinition,
  apply: enterpriseRoles.ApplyDefinition,
  valid: (value) => verifiedImpact(props.action, value),
  denied: () => emit('denied'),
  saved: (row) => emit('saved', row),
});
const summary = computed(() => impact.value?.row);
// 已有角色写改前改后。删除没有改后的状态，由上面的提示说明后果。
const changes = computed(() =>
  props.action === 'DELETE'
    ? []
    : roleChanges(props.action, props.row, summary.value),
);
// 新建时还没有改前内容，把要建的资料列全。
const facts = computed(() => {
  const row = { ...fields, ...summary.value };
  const list = [{ key: 'name', label: t('name'), value: row.name }];
  // 编码只在新建时提交，启停和编辑不带。
  if (props.action === 'CREATE')
    list.push(
      { key: 'code', label: t('code'), value: row.code },
      { key: 'description', label: t('description'), value: row.description },
    );
  return [...list, { key: 'reason', label: t('reason'), value: fields.reason }];
});
// 只向父抽屉报告差异和提交锁，不复用或改写提交逻辑。
watch(fields, () => emit('dirty', draftChanged(initialFields, fields)), {
  deep: true,
});
watch(busy, (value) => emit('busy', value));

// 只有新增需要提交编码。启停、删除、归档都不夹带名称和职责编辑。
function next() {
  const key = definitionError(props.action, fields);
  if (key) {
    issue.value = errors[key];
    return;
  }
  void preview(definitionChange(props.action, fields, props.row));
}
onBeforeUnmount(() => clear());
</script>
<template>
  <h2 class="role-title">{{ t(source ? 'COPY' : action) }}</h2>
  <p v-if="source" class="mb-3">{{ t('source') }} · {{ source.name }}</p>
  <p v-else-if="row" class="mb-3">{{ row.name }}</p>
  <!-- 填写和确认时都看得到后果。 -->
  <OsNotice
    v-if="hints[action]"
    class="mb-4"
    :kind="destructive ? 'warn' : 'note'"
  >
    {{ t(hints[action]) }}
  </OsNotice>
  <RoleReview
    :busy="busy"
    :issue="issue"
    :impact="impact"
    :danger="destructive"
    :label="$t(`osAccess.role.do.${action}`)"
    @preview="next"
    @confirm="confirm()"
    @back="clear()"
    @cancel="emit('cancel')"
  >
    <Form layout="vertical" :disabled="busy">
      <template v-if="editable">
        <Form.Item required :label="t('name')">
          <Input
            v-model:value="fields.name"
            data-testid="role-name"
            :maxlength="64"
          />
        </Form.Item>
        <Form.Item
          v-if="action === 'CREATE'"
          required
          :label="t('code')"
          :extra="t('codeHint')"
        >
          <Input
            v-model:value="fields.code"
            data-testid="role-code"
            :maxlength="128"
          />
        </Form.Item>
        <Form.Item required :label="t('description')">
          <Input.TextArea
            v-model:value="fields.description"
            data-testid="role-description"
            :maxlength="500"
            :rows="3"
          />
        </Form.Item>
      </template>
      <Form.Item :required="destructive" :label="t('reason')">
        <Input.TextArea
          v-model:value="fields.reason"
          data-testid="role-reason"
          :maxlength="500"
          :rows="2"
        />
      </Form.Item>
    </Form>
    <template #summary>
      <OsChange v-if="changes.length > 0" :rows="changes" />
      <OsFacts :rows="facts" />
    </template>
  </RoleReview>
</template>
<style scoped src="./role.css"></style>
