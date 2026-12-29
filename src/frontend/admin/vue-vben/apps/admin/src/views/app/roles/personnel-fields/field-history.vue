<script setup lang="ts">
// 线稿 54 的修改记录查询，只读展示，没有修改和删除入口。
import type { FieldHistoryFilters, FieldHistoryRow } from './field-history';

import { computed, ref, watch } from 'vue';

import { $t } from '@vben/locales';

import { usePersonnel } from '#/api';
import { PersonnelQuery, PersonnelState } from '#/views/app/personnel/shared';

import { flattenFieldHistory, makeHistoryQuery } from './field-history';
import { cellLabel, fieldLabel } from './field-label';

const props = defineProps<{
  duties: string[]; // 当前服务端职责目录
  fields: string[]; // 当前服务端资料目录
  scope: { companyKey: string; orgId?: number }; // 当前公司或门店
  scopeName: string; // 当前公司或门店中文名称
}>();
const api = usePersonnel();
const busy = ref(false);
const failed = ref(false);
const filters = ref<FieldHistoryFilters>({});
const page = ref(1);
const rows = ref<FieldHistoryRow[]>([]);
const total = ref('0');
let sequence = 0;

// 修改人选项只从已返回历史记录提取，不读取通用用户目录。
const memberOptions = computed(() => {
  const people = new Map<number, string>();
  for (const row of rows.value) {
    const { memberId, memberName } = row.record;
    if (memberId && memberName) people.set(memberId, memberName);
  }
  return [...people].map(([value, label]) => ({ value, label }));
});

// 筛选表单使用已注册组件，修改人按姓名选择后传成员账号。
const schema = computed(() => [
  selectSchema('duty', 'historyDuty', props.duties, 'duties'),
  selectSchema('field', 'historyField', props.fields, 'fields'),
  {
    component: 'Select',
    fieldName: 'memberId',
    label: $t('personnelFields.historyMember'),
    componentProps: {
      allowClear: true,
      showSearch: true,
      options: memberOptions.value,
      placeholder: $t('personnelFields.select'),
    },
  },
  {
    component: 'RangePicker',
    fieldName: 'range',
    label: $t('personnelFields.historyTime'),
    componentProps: { allowClear: true },
  },
  {
    component: 'Input',
    fieldName: 'reason',
    label: $t('personnelFields.historyReason'),
    componentProps: { allowClear: true },
  },
]);

// 下拉选项复用本卡业务名称。
function selectSchema(
  fieldName: string,
  label: string,
  values: string[],
  group: 'duties' | 'fields',
) {
  return {
    component: 'Select',
    fieldName,
    label: $t(`personnelFields.${label}`),
    componentProps: {
      allowClear: true,
      options: values.map((value) => ({
        value,
        label: fieldLabel(group, value),
      })),
      placeholder: $t('personnelFields.select'),
    },
  };
}

// 日期只采用用户选择的年月日，不推算浏览器时区。
function queryValues(values: Record<string, any>): FieldHistoryFilters {
  const { range, ...rest } = values;
  return {
    ...rest,
    from: range?.[0]?.format('YYYY-MM-DD'),
    until: range?.[1]?.format('YYYY-MM-DD'),
  };
}

// 每次查询只接纳最新条件和作用域的响应。
async function load() {
  const current = ++sequence;
  busy.value = true;
  failed.value = false;
  try {
    const query = makeHistoryQuery(props.scope, filters.value, page.value);
    const result = await api.fields.FieldHistory(query);
    if (current !== sequence) return;
    rows.value = flattenFieldHistory(result);
    total.value = result.total ?? '0';
  } catch {
    if (current === sequence) failed.value = true;
  } finally {
    if (current === sequence) busy.value = false;
  }
}

// 搜索或重置都从第一页重新查询。
function search(values: Record<string, any>) {
  filters.value = queryValues(values);
  page.value = 1;
  return load();
}

// 保留接口原始时刻的日期和时分，不用浏览器重新换算。
function timeText(value?: string) {
  return value ? value.replace('T', ' ').slice(0, 16) : '';
}

// 分页总数仅用于控件，标题仍展示原始十进制文本。
const pageTotal = computed(() =>
  Math.min(Number.MAX_SAFE_INTEGER, Number(total.value)),
);
const state = computed(() => {
  if (busy.value) return 'loading';
  if (failed.value) return 'failed';
  return rows.value.length > 0 ? 'ready' : 'empty';
});
const columns = computed(() =>
  [
    ['changedAt', 'historyTime'],
    ['memberId', 'historyMember'],
    ['scope', 'historyWhere'],
    ['duty', 'historyDuty'],
    ['field', 'historyField'],
    ['before', 'before'],
    ['after', 'after'],
    ['reason', 'historyReason'],
  ].map(([dataIndex, key]) => ({
    dataIndex,
    key: dataIndex,
    title: $t(`personnelFields.${key}`),
  })),
);
watch(() => props.scope, load, { deep: true, immediate: true });
</script>

<template>
  <section>
    <PersonnelQuery :schema="schema" @search="search" />
    <div class="bg-card mt-4 rounded-md p-4">
      <h3 class="mb-4 font-semibold">
        {{ $t('personnelFields.history') }}
        <span class="text-muted-foreground font-normal">
          {{ $t('personnelFields.total', { count: total }) }}
        </span>
      </h3>
      <PersonnelState
        :state="state"
        :empty-text="$t('personnelFields.empty')"
        :message="$t('personnelFields.historyFailed')"
        @retry="load"
      >
        <!-- 与设置区同屏时缩小内边距，短权限值和表头保持完整。 -->
        <a-table
          size="small"
          class="permission-history"
          :columns="columns"
          :data-source="rows"
          :pagination="{
            current: page,
            pageSize: 20,
            total: pageTotal,
            showSizeChanger: false,
          }"
          row-key="commandId"
          @change="
            (pager: any) => {
              page = pager.current;
              load();
            }
          "
        >
          <template #bodyCell="{ column, record }">
            <template v-if="column.dataIndex === 'changedAt'">
              {{ timeText(record.record.changedAt) }}
            </template>
            <template v-else-if="column.dataIndex === 'memberId'">
              {{ record.record.memberName }}
            </template>
            <template v-else-if="column.dataIndex === 'scope'">
              {{ scopeName }}
            </template>
            <template v-else-if="column.dataIndex === 'duty'">
              {{ fieldLabel('duties', record.duty) }}
            </template>
            <template v-else-if="column.dataIndex === 'field'">
              {{ fieldLabel('fields', record.field) }}
            </template>
            <template v-else-if="column.dataIndex === 'before'">
              {{ cellLabel(record.before) }}
            </template>
            <template v-else-if="column.dataIndex === 'after'">
              {{ cellLabel(record.after) }}
            </template>
            <template v-else-if="column.dataIndex === 'reason'">
              {{ record.record.reason }}
            </template>
          </template>
        </a-table>
      </PersonnelState>
    </div>
  </section>
</template>

<style scoped>
/* 保持表头和原、新权限横排，原因等长文本可换行。 */
.permission-history :deep(th),
.permission-history :deep(td:nth-child(6)),
.permission-history :deep(td:nth-child(7)) {
  white-space: nowrap;
}
</style>
