<script setup lang="ts">
// 一个角色对一类资料的看、改两个勾。表格和手机清单共用，规则只写在这里。
import type { FieldPermission } from './field-catalog';
import type { FieldCell, FieldColumn } from './field-matrix';

import { $t } from '@vben/locales';

import { Checkbox } from 'ant-design-vue';

import { OsStatus } from '#/components/os';

import { allowedCellStates, fieldPermission } from './field-catalog';
import { fieldLabel } from './field-label';

const props = defineProps<{
  column: FieldColumn; // 这个角色的全部资料设置
  compareColumns?: FieldColumn[]; // 公司设置，用于标出门店差异
  disabled?: boolean; // 读取、预览或保存期间禁止编辑
  field: string; // 资料类别
  permissions?: FieldPermission[]; // 每格能否编辑、允许值和中文原因
}>();
const emit = defineEmits<{
  change: [duty: string, field: string, value: FieldCell];
}>();

// 缺单元格与明确不显示都按未开放处理。
function value(column: FieldColumn) {
  return column.cells?.[props.field] ?? 'none';
}

// 勾选改必带看，取消看必取消改，目标值还须在允许子集内。
function toggle(kind: 'read' | 'write') {
  const next = nextState(kind);
  if (unavailable(next)) return;
  emit('change', props.column.duty ?? '', props.field, next);
}

// 当前状态与点击的看改框共同确定目标状态。
function nextState(kind: 'read' | 'write') {
  const current = value(props.column);
  if (kind === 'write') return current === 'write' ? 'read' : 'write';
  return current === 'none' ? 'read' : 'none';
}

// 本格的元数据，只按角色和资料同时匹配。
function meta() {
  return fieldPermission(
    props.permissions ?? [],
    props.column.duty,
    props.field,
  );
}

// 缺少元数据、禁改或目标值不允许时均不可点击。
function unavailable(next: FieldCell) {
  const allowed = allowedCellStates(
    props.permissions ?? [],
    props.column.duty,
    props.field,
  );
  return Boolean(
    props.disabled || !meta()?.editable || !allowed.includes(next),
  );
}

// 禁用原因使用服务端中文原文。
function restriction() {
  return meta()?.reason ?? '';
}

// 门店独立设置与公司原值不同的单元格要标出来。
function differs() {
  const original = props.compareColumns?.find(
    (row) => row.duty === props.column.duty,
  );
  return original && value(original) !== value(props.column);
}

// 读屏逐个勾选框时要听得出是谁的哪类资料。
function name(action: 'read' | 'write') {
  return $t('osAccess.fields.cell', {
    action: $t(`personnelFields.${action}`),
    duty: fieldLabel('duties', props.column.duty),
    field: fieldLabel('fields', props.field),
  });
}
</script>

<template>
  <div class="field-cell">
    <!-- 看和改各一个勾，改成立时看一定成立。 -->
    <div class="field-cell-checks">
      <Checkbox
        :aria-label="name('read')"
        :checked="value(column) !== 'none'"
        :disabled="unavailable(nextState('read'))"
        :title="restriction()"
        :data-testid="`read-${column.duty}-${field}`"
        @change="toggle('read')"
      >
        {{ $t('personnelFields.read') }}
      </Checkbox>
      <Checkbox
        :aria-label="name('write')"
        :checked="value(column) === 'write'"
        :disabled="unavailable(nextState('write'))"
        :title="restriction()"
        :data-testid="`write-${column.duty}-${field}`"
        @change="toggle('write')"
      >
        {{ $t('personnelFields.write') }}
      </Checkbox>
    </div>
    <!-- 不同和限制都写成文字，不靠悬停和底色。 -->
    <OsStatus v-if="differs()">{{ $t('osAccess.fields.differs') }}</OsStatus>
    <p v-if="restriction()">{{ restriction() }}</p>
  </div>
</template>

<style scoped>
/* 一格放不下两个勾时换行，不撑宽表格。 */
.field-cell-checks {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s1) var(--os-s3);
}

/* 组件库给相邻的勾加了左边距，这里统一用间距。 */
.field-cell-checks :deep(.ant-checkbox-wrapper) {
  align-items: center;
  margin-inline-start: 0;

  /* 手机上每个勾都有 44 的点击区。 */
  @media (width <= 760px) {
    min-width: 64px;
    min-height: 44px;
  }
}

/* 字紧跟自己的勾，两组之间才留空。 */
.field-cell-checks :deep(.ant-checkbox + span) {
  padding-inline: var(--os-s1) 0;
}

.field-cell p {
  margin: 2px 0 0;
  font-size: var(--os-t-xs);
  color: var(--os-ink-3);
  overflow-wrap: anywhere;
}
</style>
