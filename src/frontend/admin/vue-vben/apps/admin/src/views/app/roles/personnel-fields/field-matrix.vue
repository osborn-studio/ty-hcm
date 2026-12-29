<script setup lang="ts">
// 线稿 51、52 的五职责矩阵，只渲染服务端返回的职责与资料。
import type { FieldCell, FieldColumn } from './field-matrix';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { fieldLabel, matrixFields } from './field-label';

const props = defineProps<{
  columns: FieldColumn[]; // 当前矩阵草稿或只读快照
  compareColumns?: FieldColumn[]; // 公司设置，用于标出门店差异
  disabled?: boolean; // 读取、预览或保存期间禁止编辑
  editable?: boolean; // 后端已返回逐格编辑元数据
  restrictions?: Record<string, string>; // 不可放开格子的服务端原因
}>();
const emit = defineEmits<{
  change: [duty: string, field: string, value: FieldCell];
}>();
const fields = computed(() => matrixFields(props.columns));

// 缺单元格与明确不显示都按未开放处理。
function value(column: FieldColumn, field: string) {
  return column.cells?.[field] ?? 'none';
}

// 勾选改必带看，取消看必取消改。
function toggle(
  duty: string | undefined,
  field: string,
  kind: 'read' | 'write',
) {
  const column = props.columns.find((row) => row.duty === duty);
  if (!props.editable || !column || props.disabled || restriction(duty, field))
    return;
  const current = value(column, field);
  // 看和改分别归约，避免嵌套条件遗漏联动。
  const next = kind === 'write' ? writeState(current) : readState(current);
  emit('change', duty ?? '', field, next);
}

// 改状态切换后始终保留看。
function writeState(current: string): FieldCell {
  return current === 'write' ? 'read' : 'write';
}

// 看状态在显示与不显示之间切换。
function readState(current: string): FieldCell {
  return current === 'none' ? 'read' : 'none';
}

// 禁用原因来自接口补充，不在前端猜测权限。
function restriction(duty: string | undefined, field: string) {
  return props.restrictions?.[`${duty}:${field}`] ?? '';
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
            v-for="column in columns"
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
            v-for="column in columns"
            :key="column.duty"
            class="px-3 py-3 text-center"
            :class="{ 'bg-warning/10': differs(column, field) }"
          >
            <a-checkbox
              :checked="value(column, field) !== 'none'"
              :disabled="
                !editable ||
                disabled ||
                Boolean(restriction(column.duty, field))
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
                !editable ||
                disabled ||
                Boolean(restriction(column.duty, field))
              "
              :title="restriction(column.duty, field)"
              :data-testid="`write-${column.duty}-${field}`"
              @change="toggle(column.duty, field, 'write')"
            >
              {{ $t('personnelFields.write') }}
            </a-checkbox>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
