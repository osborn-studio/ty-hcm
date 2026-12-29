<script setup lang="ts">
// 图19检查结果。只显示可见列，问题清单仅使用预检返回的专用文件。
import type { Preview } from './transfer';

import { computed, ref } from 'vue';

import { t } from './labels';
import { columnField, issueRows, splitLines } from './selection';
import SummaryCards from './summary-cards.vue';

const props = defineProps<{ result: Preview }>();
defineEmits<{ report: []; verify: [value: string] }>();
const expanded = ref(false); // 默认只显示前四行
const lines = computed(() => props.result.lines ?? []);
const summary = computed(() => splitLines(lines.value));
const ready = computed(() =>
  lines.value.filter((row) => row.state === 'ELIGIBLE' && row.key),
);
// 同一行的多条问题全部展示，不能假定错误顺序与名单一致。
const problems = computed(() => {
  const issues = issueRows(props.result.issues ?? []);
  const rows = new Map(lines.value.map((line) => [line.row, line]));
  const seen = new Set(issues.map((issue) => issue.row));
  const extra = summary.value.problems.filter(
    (line) => line.row && !seen.has(line.row),
  );
  return [
    ...issues.map((issue) => ({ ...issue, ...rows.get(issue.row) })),
    ...extra.map((line) => ({
      ...rows.get(line.row),
      column: 0,
      problem: problem(line.state),
      fix: solution(line.state),
    })),
  ];
});

// 原表定位后补充对应人事项名称。
function columnLabel(column?: number) {
  if (!column) return t('person');
  const field = columnField(column);
  return [field ? t(field) : '', t('columnNo', { n: column })]
    .filter(Boolean)
    .join(' · ');
}

// 未标明原因时引导核对原表，不回显服务代码。
function problem(state?: string) {
  if (state === 'VERIFY') return t('verify');
  if (state === 'REHIRE') return t('former');
  return state === 'ORIGINAL' ? t('original') : t('checkFile');
}
// 原号与重入分别处理。
function solution(state?: string) {
  if (state === 'ORIGINAL') return t('original');
  return state === 'REHIRE' ? t('rehireFix') : t('correct');
}
const issueCount = computed(
  () => new Set(problems.value.map((row) => row.row)).size,
);
const columns = computed(() =>
  (['name', 'storeName', 'positionName', 'start'] as const).filter((k) =>
    ready.value.some((row) => row[k]),
  ),
);
const labels = {
  name: 'name',
  storeName: 'store',
  positionName: 'post',
  start: 'start',
}; // 获准列标题
const showName = computed(() => problems.value.some((row) => row.name));
</script>
<template>
  <SummaryCards
    :total="summary.ready.length + summary.accepted.length + issueCount"
    :eligible="summary.ready.length"
    :invalid="issueCount"
  />
  <p v-if="summary.accepted.length > 0">
    {{ t('success', { n: summary.accepted.length }) }} · {{ t('original') }}
  </p>
  <div v-if="problems.length > 0 || result.state === 'FAILED'" class="mb-5">
    <header class="flex items-center justify-between">
      <strong>{{ t('issues', { n: issueCount }) }}</strong>
      <a-button v-if="result.content" type="link" @click="$emit('report')">
        {{ t('report') }}
      </a-button>
    </header>
    <table v-if="problems.length > 0">
      <thead>
        <tr>
          <th>{{ t('row') }}</th>
          <th v-if="showName">{{ t('name') }}</th>
          <th>{{ t('column') }}</th>
          <th>{{ t('problem') }}</th>
          <th>{{ t('fix') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="(line, i) in problems" :key="i">
          <td>{{ t('rowNo', { n: line.row ?? '' }) }}</td>
          <td v-if="showName">{{ line.name }}</td>
          <td>
            {{ columnLabel(line.column) }}
          </td>
          <td>{{ line.problem }}</td>
          <td>
            <template v-if="line.state === 'VERIFY' && line.registration">
              <div>{{ line.registration }}</div>
              <a-popconfirm
                :title="t('verified')"
                :ok-text="t('fresh')"
                @confirm="$emit('verify', line.registration!)"
              >
                <a-button type="link">{{ t('verify') }}</a-button>
              </a-popconfirm>
            </template>
            <template v-else>{{ line.fix }}</template>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
  <template v-if="ready.length > 0">
    <strong>{{ t('ready', { n: summary.ready.length }) }}</strong>
    <table>
      <thead>
        <tr>
          <th>{{ t('row') }}</th>
          <th v-for="field in columns" :key="field">{{ t(labels[field]) }}</th>
          <th>{{ t('hint') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="line in expanded ? ready : ready.slice(0, 4)"
          :key="line.key"
        >
          <td>{{ t('rowNo', { n: line.row ?? '' }) }}</td>
          <td v-for="field in columns" :key="field">{{ line[field] }}</td>
          <td>
            <a-tag v-if="line.shortage" color="orange">
              {{ t('shortage') }}
            </a-tag>
            <div v-if="line.needSupervisor">{{ t('manager') }}</div>
          </td>
        </tr>
      </tbody>
    </table>
    <a-button
      v-if="!expanded && ready.length > 4"
      type="link"
      @click="expanded = true"
    >
      {{ t('show', { n: ready.length - 4 }) }}
    </a-button>
  </template>
</template>
<style scoped>
table {
  width: 100%;
  margin-top: 14px;
  text-align: left;
}

td,
th {
  padding: 10px 8px;
  border-bottom: 1px solid hsl(var(--border));
}

th {
  white-space: nowrap;
  background: hsl(var(--muted));
}
</style>
