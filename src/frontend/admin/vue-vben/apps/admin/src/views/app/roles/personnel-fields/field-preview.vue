<script setup lang="ts">
// 线稿 53 的保存前对照、影响范围与原因确认。
import type { FieldPreview } from './field-matrix';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { Modal, Textarea } from 'ant-design-vue';

import { OsChange, OsFacts, OsNotice } from '#/components/os';

import { cellLabel, fieldLabel } from './field-label';

const props = defineProps<{
  busy?: boolean; // 保存期间禁止重复确认
  canSave?: boolean; // 原因和预览凭证均已核对
  open: boolean; // 是否显示确认层
  preview: FieldPreview; // 服务端差异与影响范围
  problem?: string; // 保存没有成功的原因，弹窗开着时写在这里
  reason: string; // 保留中的修改原因
  scopeName: string; // 公司或门店中文名称
}>();
const emit = defineEmits<{
  cancel: [];
  save: [];
  'update:reason': [value: string];
}>();
const differences = computed(() => props.preview.differences ?? []);

// 工资金额变化保留线稿中的敏感资料提醒。
const salary = computed(() =>
  differences.value.some((row) =>
    ['salary', 'salaryAmount'].includes(row.field ?? ''),
  ),
);

// 变化表一行写清哪个角色的哪类资料。
const rows = computed(() =>
  differences.value.map((row) => ({
    after: cellLabel(row.after),
    before: cellLabel(row.before),
    label: `${fieldLabel('duties', row.duty)} · ${fieldLabel('fields', row.field)}`,
  })),
);

// 能做的事变少才算收回，只用来提醒，不影响能不能保存。
const levels: Record<string, number> = { read: 1, write: 2 };
const revoked = computed(
  () =>
    differences.value.filter(
      (row) => (levels[row.after ?? ''] ?? 0) < (levels[row.before ?? ''] ?? 0),
    ).length,
);

// 没有返回的数字写没有读到，零是有效结果。
function counted(key: string, count?: number) {
  return count === undefined
    ? $t('osAccess.fields.unread')
    : $t(key, { count });
}
const impact = computed(() => [
  {
    key: 'members',
    label: $t('personnelFields.impact'),
    value: counted('personnelFields.impactMembers', props.preview.eligible),
  },
  {
    key: 'changing',
    label: $t('osAccess.fields.changing'),
    value: counted('osAccess.fields.places', props.preview.affected?.length),
  },
  {
    key: 'unchanged',
    label: $t('osAccess.fields.unchanged'),
    value: counted('osAccess.fields.places', props.preview.unchanged?.length),
  },
]);

// 恢复沿用使用线稿 55 的专用提示，其他修改保留差异确认标题。
const title = computed(() =>
  props.preview.mode === 'INHERIT'
    ? $t('personnelFields.restoreConfirm')
    : $t('personnelFields.confirmTitle', { scope: props.scopeName }),
);
const effect = computed(() =>
  props.preview.mode === 'INHERIT'
    ? $t('personnelFields.restoreHint')
    : $t('personnelFields.saveEffect'),
);
const okText = computed(() =>
  props.preview.mode === 'INHERIT'
    ? $t('personnelFields.confirmRestore')
    : $t('personnelFields.confirmSave'),
);

// 原因留在父级会话，返回修改或保存失败都不丢失。
function updateReason(event: Event) {
  emit('update:reason', (event.target as HTMLTextAreaElement).value);
}
</script>

<template>
  <Modal
    :open="open"
    :title="title"
    :confirm-loading="busy"
    :ok-text="okText"
    :cancel-text="$t('personnelFields.backEdit')"
    :ok-button-props="{ disabled: !canSave }"
    :width="560"
    @ok="emit('save')"
    @cancel="emit('cancel')"
  >
    <div class="field-preview">
      <!-- 办不下去的单据和保存失败先说，不让人白填原因。 -->
      <OsNotice v-if="preview.mandatoryViolation || preview.blocked" kind="bad">
        <strong>{{ $t('personnelFields.blockedTitle') }}</strong>
        <div>
          {{
            $t('personnelFields.blockedImpact', {
              count: preview.blocked ?? 0,
            })
          }}
        </div>
      </OsNotice>
      <OsNotice v-if="problem" kind="bad">{{ problem }}</OsNotice>
      <!-- 改前改后逐项对照，最后一行写什么不变。 -->
      <OsChange
        v-if="rows.length > 0"
        :keep="$t('osAccess.fields.keep')"
        :rows="rows"
      />
      <p v-else>{{ $t('osAccess.fields.noDiff') }}</p>
      <OsFacts :rows="impact" />
      <OsNotice v-if="revoked > 0" kind="warn">
        {{ $t('osAccess.fields.revoke', { count: revoked }) }}
      </OsNotice>
      <OsNotice v-if="salary" kind="warn">
        {{ $t('personnelFields.salaryWarning') }}
      </OsNotice>
      <p>{{ effect }}</p>
      <!-- 原因必填，没写之前保存按钮不能点。 -->
      <div>
        <label for="field-change-reason">
          {{ $t('personnelFields.reason') }}
        </label>
        <Textarea
          id="field-change-reason"
          :value="reason"
          :placeholder="$t('personnelFields.reasonPlaceholder')"
          :maxlength="500"
          :rows="3"
          aria-describedby="field-change-required"
          data-testid="field-reason"
          required
          @input="updateReason"
        />
        <p v-if="!reason.trim()" id="field-change-required">
          {{ $t('personnelFields.reasonRequired') }}
        </p>
      </div>
    </div>
  </Modal>
</template>

<style scoped>
.field-preview {
  display: flex;
  flex-direction: column;
  gap: var(--os-s3);
}

.field-preview p {
  margin: 0;
  color: var(--os-ink-2);
}

.field-preview label {
  display: block;
  margin-bottom: var(--os-s1);
  font-weight: var(--os-w-medium);
}
</style>
