<script setup lang="ts">
// 线稿 53 的保存前对照、影响范围与原因确认。
import type { FieldPreview } from './field-matrix';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { cellLabel, fieldLabel } from './field-label';

const props = defineProps<{
  busy?: boolean; // 保存期间禁止重复确认
  canSave?: boolean; // 原因和预览凭证均已核对
  open: boolean; // 是否显示确认层
  preview: FieldPreview; // 服务端差异与影响范围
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
  <a-modal
    :open="open"
    :title="title"
    :confirm-loading="busy"
    :ok-text="okText"
    :cancel-text="$t('personnelFields.backEdit')"
    :ok-button-props="{ disabled: !canSave }"
    width="920px"
    @ok="emit('save')"
    @cancel="emit('cancel')"
  >
    <a-alert
      v-if="preview.mandatoryViolation || preview.blocked"
      class="mb-4"
      type="error"
      show-icon
      :message="$t('personnelFields.blockedTitle')"
      :description="
        $t('personnelFields.blockedImpact', { count: preview.blocked ?? 0 })
      "
    />
    <table class="mb-4 w-full table-fixed text-left">
      <thead class="bg-muted">
        <tr>
          <th class="p-3">{{ $t('personnelFields.duty') }}</th>
          <th class="p-3">{{ $t('personnelFields.field') }}</th>
          <th class="p-3">{{ $t('personnelFields.before') }}</th>
          <th class="p-3">{{ $t('personnelFields.after') }}</th>
          <th class="p-3">{{ $t('personnelFields.impact') }}</th>
        </tr>
      </thead>
      <tbody class="divide-border divide-y">
        <tr v-for="(row, index) in differences" :key="index">
          <td class="p-3">{{ fieldLabel('duties', row.duty) }}</td>
          <td class="p-3">{{ fieldLabel('fields', row.field) }}</td>
          <td class="p-3">{{ cellLabel(row.before) }}</td>
          <td class="text-primary p-3">{{ cellLabel(row.after) }}</td>
          <td class="p-3">
            {{
              $t('personnelFields.impactMembers', {
                count: preview.eligible ?? 0,
              })
            }}
          </td>
        </tr>
      </tbody>
    </table>
    <p class="mb-4">
      {{
        $t('personnelFields.impactStores', {
          affected: preview.affected?.length ?? 0,
          unchanged: preview.unchanged?.length ?? 0,
        })
      }}
    </p>
    <a-alert
      v-if="salary"
      class="mb-4"
      type="warning"
      show-icon
      :message="$t('personnelFields.salaryWarning')"
    />
    <label class="mb-2 block font-medium" for="field-change-reason">
      <span class="text-error">*</span> {{ $t('personnelFields.reason') }}
    </label>
    <a-textarea
      id="field-change-reason"
      :value="reason"
      :placeholder="$t('personnelFields.reasonPlaceholder')"
      :maxlength="500"
      :rows="3"
      data-testid="field-reason"
      @input="updateReason"
    />
    <p v-if="!reason.trim()" class="text-error mt-1">
      {{ $t('personnelFields.reasonRequired') }}
    </p>
    <p class="text-muted-foreground mt-4">
      {{ effect }}
    </p>
  </a-modal>
</template>
