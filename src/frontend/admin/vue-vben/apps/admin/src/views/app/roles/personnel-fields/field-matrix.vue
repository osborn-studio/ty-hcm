<script setup lang="ts">
// 线稿 51、52 的五职责矩阵，只渲染服务端返回的职责与资料。电脑和平板用这张表。
import type { FieldPermission } from './field-catalog';
import type { FieldCell, FieldColumn } from './field-matrix';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import CellView from './field-cell.vue';
import { fieldLabel, matrixColumns, matrixFields } from './field-label';
import { dutyScope } from './field-scope';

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

// 格子已核对过允许值，这里原样上交。
function change(duty: string, field: string, value: FieldCell) {
  emit('change', duty, field, value);
}
</script>

<template>
  <!-- 列宽平分，放不下的字换行，整张表不超出页面。表很长，只在自己这一块里上下滚。 -->
  <div
    :aria-label="$t('osAccess.fields.matrix')"
    class="field-matrix-scroll"
    role="region"
    tabindex="0"
  >
    <table class="field-matrix">
      <thead>
        <tr>
          <th scope="col">{{ $t('personnelFields.field') }}</th>
          <th v-for="column in ordered" :key="column.duty" scope="col">
            <div>{{ fieldLabel('duties', column.duty) }}</div>
            <small>{{ dutyScope(column.duty) }}</small>
          </th>
        </tr>
      </thead>
      <tbody>
        <!-- 一行一类资料，每格是一个角色的看和改。 -->
        <tr v-for="field in fields" :key="field">
          <th scope="row">{{ fieldLabel('fields', field) }}</th>
          <td v-for="column in ordered" :key="column.duty">
            <CellView
              :column="column"
              :compare-columns="compareColumns"
              :disabled="disabled"
              :field="field"
              :permissions="permissions"
              @change="change"
            />
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<style scoped>
/* 表头和下面的保存按钮始终看得到，矮屏也至少露出几行。 */
.field-matrix-scroll {
  max-height: max(360px, calc(100vh - 430px));
  overflow: hidden auto;
}

.field-matrix {
  width: 100%;
  table-layout: fixed;
  border-spacing: 0;
  border-collapse: separate;
}

.field-matrix th,
.field-matrix td {
  padding: var(--os-s2) 6px;
  text-align: left;
  overflow-wrap: anywhere;
  vertical-align: top;
  border-bottom: var(--os-bw) solid var(--os-line);
}

/* 往下翻时表头留在上面，始终知道这一列是谁。 */
.field-matrix thead th {
  position: sticky;
  top: 0;
  z-index: 1;
  font-weight: var(--os-w-medium);
  background: var(--os-sunken);
}

.field-matrix small {
  font-size: var(--os-t-xs);
  font-weight: var(--os-w-normal);
  color: var(--os-ink-2);
}

/* 资料名一列窄一些，把宽度留给五个角色。 */
.field-matrix thead th:first-child {
  width: 17%;
}

.field-matrix tbody th {
  font-weight: var(--os-w-medium);
}
</style>
