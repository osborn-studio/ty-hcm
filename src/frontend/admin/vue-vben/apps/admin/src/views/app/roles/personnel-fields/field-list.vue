<script setup lang="ts">
// 手机上把矩阵拆成逐项清单：按角色看一个角色的全部资料，按资料看每个角色能做什么。
import type { FieldPermission } from './field-catalog';
import type { FieldCell, FieldColumn } from './field-matrix';

import { computed, ref } from 'vue';

import { $t } from '@vben/locales';

import { Select } from 'ant-design-vue';

import { OsList, OsSegment } from '#/components/os';

import CellView from './field-cell.vue';
import { fieldLabel, matrixColumns, matrixFields } from './field-label';
import { dutyScope } from './field-scope';

type Layout = 'duty' | 'field'; // 按角色看，或按资料看

const props = defineProps<{
  columns: FieldColumn[]; // 当前矩阵草稿
  compareColumns?: FieldColumn[]; // 公司设置，用于标出门店差异
  disabled?: boolean; // 读取、预览或保存期间禁止编辑
  permissions?: FieldPermission[]; // 每格能否编辑、允许值和中文原因
}>();
const emit = defineEmits<{
  change: [duty: string, field: string, value: FieldCell];
}>();
const by = ref<Layout>('duty');
const duty = ref('');
const field = ref('');
const ordered = computed(() => matrixColumns(props.columns));
const fields = computed(() => matrixFields(props.columns));

// 选过的项目不在新设置里时退回第一项，不显示空白。
const current = computed(
  () =>
    ordered.value.find((row) => row.duty === duty.value) ?? ordered.value[0],
);
const currentField = computed(() =>
  fields.value.includes(field.value) ? field.value : (fields.value[0] ?? ''),
);

// 两种看法共用一份清单，每行都是一个角色对一类资料。
const rows = computed(() => {
  if (by.value === 'field')
    return ordered.value.map((column) => ({
      column,
      field: currentField.value,
      hint: dutyScope(column.duty),
      name: fieldLabel('duties', column.duty),
    }));
  const column = current.value;
  if (!column) return [];
  return fields.value.map((key) => ({
    column,
    field: key,
    hint: '',
    name: fieldLabel('fields', key),
  }));
});

// 两种看法，蓝色只表示正在用的那种。
const layouts = computed<{ label: string; value: Layout }[]>(() => [
  { label: $t('osAccess.fields.byDuty'), value: 'duty' },
  { label: $t('osAccess.fields.byField'), value: 'field' },
]);

// 下拉项写业务名称，不写接口键。
const dutyOptions = computed(() =>
  ordered.value.map((row) => ({
    label: fieldLabel('duties', row.duty),
    value: row.duty ?? '',
  })),
);
const fieldOptions = computed(() =>
  fields.value.map((value) => ({ label: fieldLabel('fields', value), value })),
);

// 格子已核对过允许值，这里原样上交。
function change(name: string, key: string, value: FieldCell) {
  emit('change', name, key, value);
}
</script>

<template>
  <div class="field-list">
    <!-- 先定怎么看，再选看谁或看哪类资料。 -->
    <OsSegment
      v-model="by"
      :label="$t('osAccess.fields.layout')"
      :options="layouts"
    />
    <template v-if="by === 'duty'">
      <Select
        :value="current?.duty"
        :aria-label="$t('osAccess.fields.pickDuty')"
        :options="dutyOptions"
        @update:value="duty = String($event)"
      />
      <p>{{ dutyScope(current?.duty) }}</p>
    </template>
    <Select
      v-else
      :value="currentField"
      :aria-label="$t('osAccess.fields.pickField')"
      :options="fieldOptions"
      option-filter-prop="label"
      show-search
      @update:value="field = String($event)"
    />
    <!-- 一项一行：左边是名字，右边是看和改，限制写在下面。 -->
    <OsList :label="$t('osAccess.fields.matrix')">
      <li v-for="row in rows" :key="`${row.column.duty}-${row.field}`">
        <div>
          <strong>{{ row.name }}</strong>
          <small v-if="row.hint">{{ row.hint }}</small>
        </div>
        <CellView
          :column="row.column"
          :compare-columns="compareColumns"
          :disabled="disabled"
          :field="row.field"
          :permissions="permissions"
          @change="change"
        />
      </li>
    </OsList>
  </div>
</template>

<style scoped>
.field-list {
  display: flex;
  flex-direction: column;
  gap: var(--os-s3);
}

/* 两种看法平分一行，都够得着。 */
.field-list :deep(.os-segment button) {
  flex: 1;
  justify-content: center;
}

.field-list > p {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.field-list li {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 2px var(--os-s3);
  align-items: center;
  padding: var(--os-s2) 0;
  overflow-wrap: anywhere;
  border-bottom: var(--os-bw) solid var(--os-line);
}

.field-list li:last-child {
  border-bottom: 0;
}

/* 格子拆开排：勾在右边，不同和限制的说明在下面占满一行。 */
.field-list li :deep(.field-cell) {
  display: contents;
}

.field-list li :deep(.field-cell > :not(.field-cell-checks)) {
  grid-column: 1 / -1;
}

.field-list strong {
  display: block;
  font-weight: var(--os-w-medium);
}

.field-list small {
  font-size: var(--os-t-xs);
  color: var(--os-ink-2);
}
</style>
