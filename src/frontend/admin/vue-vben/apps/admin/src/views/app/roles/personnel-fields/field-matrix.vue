<script setup lang="ts">
// 线稿 51、52 的五职责矩阵，只渲染服务端返回的职责与资料。
import type { FieldPermission } from './field-catalog';
import type { FieldCell, FieldColumn } from './field-matrix';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { allowedCellStates } from './field-catalog';
import { fieldLabel, matrixColumns, matrixFields } from './field-label';

const props = defineProps<{
  columns: FieldColumn[]; // 当前矩阵草稿或只读快照
  compareColumns?: FieldColumn[]; // 公司设置，用于标出门店差异
  disabled?: boolean; // 读取、预览或保存期间禁止编辑
  permissions?: FieldPermission[]; // 每格能否编辑、允许值和中文原因
}>();
const emit = defineEmits<{
  change: [duty: string, field: string, value: FieldCell];
}>();
const ordered = computed(() => matrixColumns(props.columns));
const fields = computed(() => matrixFields(props.columns));

// 缺单元格与明确不显示都按未开放处理。
function value(column: FieldColumn, field: string) {
  return column.cells?.[field] ?? 'none';
}

// 勾选改必带看，取消看必取消改，目标值还须在允许子集内。
function toggle(
  duty: string | undefined,
  field: string,
  kind: 'read' | 'write',
) {
  const column = props.columns.find((row) => row.duty === duty);
  if (!column) return;
  const next = nextState(column, field, kind);
  if (unavailable(duty, field, next)) return;
  emit('change', duty ?? '', field, next);
}

// 当前状态与点击的看改框共同确定目标状态。
function nextState(column: FieldColumn, field: string, kind: 'read' | 'write') {
  const current = value(column, field);
  if (kind === 'write') return current === 'write' ? 'read' : 'write';
  return current === 'none' ? 'read' : 'none';
}

// 缺少元数据、禁改或目标值不允许时均不可点击。
function unavailable(duty: string | undefined, field: string, next: FieldCell) {
  const meta = props.permissions?.find(
    (row) => row.duty === duty && row.field === field,
  );
  const allowed = allowedCellStates(props.permissions ?? [], duty, field);
  return Boolean(props.disabled || !meta?.editable || !allowed.includes(next));
}

// 禁用原因使用服务端中文原文。
function restriction(duty: string | undefined, field: string) {
  return (
    props.permissions?.find((row) => row.duty === duty && row.field === field)
      ?.reason ?? ''
  );
}

// 门店独立设置与公司原值不同的单元格标黄。
function differs(column: FieldColumn, field: string) {
  const original = props.compareColumns?.find(
    (row) => row.duty === column.duty,
  );
  return original && value(original, field) !== value(column, field);
}

// 每类职责只显示 PRD 规定的适用范围。
function scopeHint(duty?: string) {
  const scopes: Record<string, string> = {
    approvalView: 'approverScope',
    handle: 'operatorScope',
    selfView: 'employeeScope',
    storeView: 'storeScope',
    arrivalView: 'arrivalScope',
    APPROVER: 'approverScope',
    HR: 'operatorScope',
    SELF: 'employeeScope',
    STORE_MANAGER: 'storeScope',
    approver: 'approverScope',
    employee: 'employeeScope',
    operator: 'operatorScope',
    storeManager: 'storeScope',
  };
  const key = scopes[duty ?? ''] ?? 'arrivalScope';
  return $t(`personnelFields.${key}`);
}
</script>

<template>
  <div class="overflow-x-auto">
    <table class="w-full min-w-[880px] table-fixed text-left">
      <thead class="bg-muted">
        <tr>
          <th class="w-56 px-4 py-3">{{ $t('personnelFields.field') }}</th>
          <th
            v-for="column in ordered"
            :key="column.duty"
            class="px-3 py-3 text-center"
          >
            <div>{{ fieldLabel('duties', column.duty) }}</div>
            <small class="text-muted-foreground font-normal">
              {{ scopeHint(column.duty) }}
            </small>
          </th>
        </tr>
      </thead>
      <tbody class="divide-border divide-y">
        <tr v-for="field in fields" :key="field">
          <th scope="row" class="px-4 py-3 font-normal">
            {{ fieldLabel('fields', field) }}
          </th>
          <td
            v-for="column in ordered"
            :key="column.duty"
            class="px-3 py-3 text-center"
            :class="{ 'bg-warning/10': differs(column, field) }"
          >
            <a-checkbox
              :checked="value(column, field) !== 'none'"
              :disabled="
                unavailable(
                  column.duty,
                  field,
                  nextState(column, field, 'read'),
                )
              "
              :title="restriction(column.duty, field)"
              :data-testid="`read-${column.duty}-${field}`"
              @change="toggle(column.duty, field, 'read')"
            >
              {{ $t('personnelFields.read') }}
            </a-checkbox>
            <a-checkbox
              class="ml-2"
              :checked="value(column, field) === 'write'"
              :disabled="
                unavailable(
                  column.duty,
                  field,
                  nextState(column, field, 'write'),
                )
              "
              :title="restriction(column.duty, field)"
              :data-testid="`write-${column.duty}-${field}`"
              @change="toggle(column.duty, field, 'write')"
            >
              {{ $t('personnelFields.write') }}
            </a-checkbox>
            <p
              v-if="restriction(column.duty, field)"
              class="text-muted-foreground mt-1 text-xs"
            >
              {{ restriction(column.duty, field) }}
            </p>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
