<script setup lang="ts">
// 线稿 54 的修改记录查询，按时间线只读展示，没有修改和删除入口。
import type {
  FieldHistoryFilters,
  FieldHistoryPage,
  FieldHistoryRow,
} from './field-history';

import { computed, ref, watch } from 'vue';

import { $t } from '@vben/locales';

import { Pagination } from 'ant-design-vue';

import { personnelFailure, usePersonnel } from '#/api';
import { OsCard, OsState, OsTimeline } from '#/components/os';
import { PersonnelQuery } from '#/views/app/personnel/shared';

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
const failed = ref<'' | 'denied' | 'failed'>('');
const filters = ref<FieldHistoryFilters>({});
const page = ref(1);
const records = ref<NonNullable<FieldHistoryPage['items']>>([]);
const total = ref('0');
let sequence = 0;

// 修改人选项只从已返回历史记录提取，不读取通用用户目录。
const memberOptions = computed(() => {
  const people = new Map<number, string>();
  for (const { memberId, memberName } of records.value) {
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
  failed.value = '';
  try {
    const query = makeHistoryQuery(props.scope, filters.value, page.value);
    const result = await api.fields.FieldHistory(query);
    if (current !== sequence) return;
    records.value = result.items ?? [];
    total.value = result.total ?? '0';
  } catch (error) {
    // 没权限和没读到是两回事，说法要分开。
    if (current === sequence)
      failed.value = personnelFailure(error) === 403 ? 'denied' : 'failed';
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
  if (failed.value) return failed.value;
  return records.value.length > 0 ? 'ready' : 'empty';
});

// 一处变化写成一句话，改前改后都在里面。
function changeText(row: FieldHistoryRow) {
  return $t('osAccess.fields.change', {
    after: cellLabel(row.after),
    before: cellLabel(row.before),
    duty: fieldLabel('duties', row.duty),
    field: fieldLabel('fields', row.field),
  });
}

// 没有逐项变化的是整体改设置方式，写明改成了哪一种。
function summary(name: string, count: number, mode?: string) {
  if (count === 0) {
    const key = mode === 'INDEPENDENT' ? 'independent' : 'inheritCompany';
    return $t('osAccess.fields.modeOnly', {
      mode: $t(`personnelFields.${key}`),
    });
  }
  return name
    ? $t('osAccess.fields.changedBy', { count, name })
    : $t('osAccess.fields.changedCount', { count });
}

// 一次保存是一条记录，时间用接口原值。
const timeline = computed(() =>
  records.value.map((record, index) => {
    const changes = flattenFieldHistory({ items: [record], total: '1' });
    const name = record.memberName ?? '';
    return {
      changes: changes.map((row) => changeText(row)),
      key: record.commandId || index,
      member: name || $t('os.none'),
      reason: record.reason || $t('os.none'),
      text: summary(name, changes.length, record.mode),
      time: timeText(record.changedAt) || $t('os.none'),
    };
  }),
);

// 时间线组件只认时间和文字，其余内容在这里取回。
function details(row: unknown) {
  return row as (typeof timeline.value)[number];
}

// 翻页保留筛选条件，按页码重新读取。
function turn(next: number) {
  page.value = next;
  void load();
}
watch(() => props.scope, load, { deep: true, immediate: true });
</script>

<template>
  <div class="field-history">
    <PersonnelQuery :schema="schema" @search="search" />
    <!-- 只有读到了才写总数，失败时不让人以为没有记录。 -->
    <OsCard
      :count="
        state === 'ready'
          ? $t('personnelFields.total', { count: total })
          : undefined
      "
      :title="$t('personnelFields.history')"
    >
      <OsState
        v-if="state !== 'ready'"
        :kind="state"
        :title="
          {
            denied: undefined,
            empty: $t('personnelFields.empty'),
            failed: $t('personnelFields.history'),
            loading: undefined,
          }[state]
        "
        @retry="load"
      />
      <template v-else>
        <OsTimeline
          v-slot="{ row }"
          :label="$t('personnelFields.history')"
          :rows="timeline"
        >
          <!-- 先写谁改了几处，再逐处写从什么改成什么。 -->
          <strong>{{ row.text }}</strong>
          <ul v-if="details(row).changes.length > 0">
            <li v-for="text in details(row).changes" :key="text">
              {{ text }}
            </li>
          </ul>
          <dl>
            <div>
              <dt>{{ $t('personnelFields.historyWhere') }}</dt>
              <dd>{{ scopeName }}</dd>
            </div>
            <div>
              <dt>{{ $t('personnelFields.historyMember') }}</dt>
              <dd>{{ details(row).member }}</dd>
            </div>
            <div>
              <dt>{{ $t('personnelFields.historyReason') }}</dt>
              <dd>{{ details(row).reason }}</dd>
            </div>
          </dl>
        </OsTimeline>
        <!-- 不满一页不显示翻页。 -->
        <Pagination
          v-if="pageTotal > 20"
          class="field-history-pages"
          :current="page"
          :page-size="20"
          :show-size-changer="false"
          :total="pageTotal"
          data-testid="history-pages"
          @change="turn"
        />
      </template>
    </OsCard>
  </div>
</template>

<style scoped>
.field-history {
  display: flex;
  flex-direction: column;
  gap: var(--os-s4);
}

.field-history ul {
  padding: 0;
  margin: var(--os-s1) 0;
  list-style: none;
}

/* 数字等宽，各条的时间才对得齐。 */
.field-history :deep(time) {
  font-variant-numeric: tabular-nums;
}

/* 三项说明排成一行，放不下就换行。 */
.field-history dl {
  display: flex;
  flex-wrap: wrap;
  gap: 0 var(--os-s4);
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.field-history dl > div {
  display: flex;
  gap: var(--os-s1);
  min-width: 0;
}

.field-history dt {
  flex: none;
}

.field-history dd {
  min-width: 0;
  margin: 0;
  color: var(--os-ink);
  overflow-wrap: anywhere;
}

/* 手机上页码也要够得着。 */
.field-history-pages :deep(li) {
  @media (width <= 760px) {
    min-width: 44px;
    height: 44px;
    line-height: 42px;
  }
}
</style>
