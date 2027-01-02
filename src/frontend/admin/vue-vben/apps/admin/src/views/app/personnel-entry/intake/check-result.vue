<script setup lang="ts">
// 图19检查结果。只显示可见列，问题清单仅使用预检返回的专用文件。
import type { Preview } from './transfer';

import { computed, ref } from 'vue';

import { $t } from '@vben/locales';

import OsStatus from '../../../../components/os/os-status.vue';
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
// 名单读得出来才有人数可说，读不出时不显示 0。
const readable = computed(() => lines.value.length > 0 || issueCount.value > 0);

// 行号没有返回时写明，不留半句话。
function rowName(row?: number) {
  return row ? t('rowNo', { n: row }) : $t('os.none');
}
</script>
<template>
  <div class="check-result">
    <SummaryCards
      v-if="readable"
      :total="summary.ready.length + summary.accepted.length + issueCount"
      :eligible="summary.ready.length"
      :invalid="issueCount"
    />
    <p v-if="summary.accepted.length > 0">
      {{ t('success', { n: summary.accepted.length }) }} · {{ t('original') }}
    </p>
    <!-- 先说不能导入的和原因，再列可以导入的。 -->
    <section v-if="problems.length > 0 || result.state === 'FAILED'">
      <header>
        <h3>
          {{
            issueCount > 0
              ? t('issues', { n: issueCount })
              : $t('osEntry.intake.broken')
          }}
        </h3>
        <a-button v-if="result.content" type="link" @click="$emit('report')">
          {{ t('report') }}
        </a-button>
      </header>
      <!-- 电脑上是表格，手机上每行变成一条 -->
      <table v-if="problems.length > 0">
        <thead>
          <tr>
            <th scope="col">{{ t('row') }}</th>
            <th v-if="showName" scope="col">{{ t('name') }}</th>
            <th scope="col">{{ t('column') }}</th>
            <th scope="col">{{ t('problem') }}</th>
            <th scope="col">{{ t('fix') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="(line, i) in problems" :key="i">
            <td class="check-key check-no">{{ rowName(line.row) }}</td>
            <td v-if="showName" class="check-key check-name">
              {{ line.name || $t('os.none') }}
            </td>
            <!-- 哪一项、什么问题、怎么改，顺着读就能改 -->
            <td>{{ columnLabel(line.column) }}</td>
            <td class="check-line check-key">{{ line.problem }}</td>
            <td class="check-line">
              <!-- 逐人核实后才算新员工，要再确认一次。 -->
              <template v-if="line.state === 'VERIFY' && line.registration">
                <div>{{ t('registration') }} {{ line.registration }}</div>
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
    </section>
    <section v-if="ready.length > 0">
      <h3>{{ t('ready', { n: summary.ready.length }) }}</h3>
      <!-- 只列有权限看的列 -->
      <table>
        <thead>
          <tr>
            <th scope="col">{{ t('row') }}</th>
            <th v-for="field in columns" :key="field" scope="col">
              {{ t(labels[field]) }}
            </th>
            <th scope="col">{{ t('hint') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="line in expanded ? ready : ready.slice(0, 4)"
            :key="line.key"
          >
            <td class="check-key check-no">{{ rowName(line.row) }}</td>
            <td
              v-for="field in columns"
              :key="field"
              :class="{ 'check-key check-name': field === 'name' }"
            >
              {{ line[field] || $t('os.none') }}
            </td>
            <!-- 提醒不挡导入，只说明接下来会卡在哪里。 -->
            <td
              v-if="line.shortage || line.needSupervisor"
              class="check-line check-hint"
            >
              <OsStatus v-if="line.shortage">{{ t('shortage') }}</OsStatus>
              <OsStatus v-if="line.needSupervisor">
                {{ t('manager') }}
              </OsStatus>
            </td>
            <td v-else class="check-quiet">{{ $t('osEntry.intake.calm') }}</td>
          </tr>
        </tbody>
      </table>
      <!-- 先看四人，想看全部再展开 -->
      <a-button
        v-if="!expanded && ready.length > 4"
        type="link"
        @click="expanded = true"
      >
        {{ t('show', { n: ready.length - 4 }) }}
      </a-button>
    </section>
  </div>
</template>
<style scoped>
/* 数字、不能导入的、可以导入的，三块分开 */
.check-result {
  display: flex;
  flex-direction: column;
  gap: var(--os-s5);
}

.check-result p {
  margin: 0;
}

.check-result header {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s1) var(--os-s3);
  align-items: baseline;
  justify-content: space-between;
}

.check-result h3 {
  margin: 0;
  font-size: 16px;
  font-weight: var(--os-w-bold);
}

/* 表格铺满面板宽度 */
.check-result table {
  width: 100%;
  margin-top: var(--os-s2);
  text-align: left;
  border-collapse: collapse;
}

/* 手机上表头收起，每人一条，两到三行。 */
.check-result thead {
  @media (width <= 760px) {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
}

/* 表头只占一行 */
.check-result th {
  padding: var(--os-s2);
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-medium);
  color: var(--os-ink-2);
  white-space: nowrap;
  background: var(--os-sunken);
}

.check-result tbody tr {
  border-bottom: var(--os-bw) solid var(--os-line);

  @media (width <= 760px) {
    display: flex;
    flex-wrap: wrap;
    gap: 2px var(--os-s3);
    padding: var(--os-s3) 0;
  }
}

/* 长内容在格子里换行 */
.check-result td {
  padding: 10px var(--os-s2);
  overflow-wrap: anywhere;
  vertical-align: top;

  @media (width <= 760px) {
    display: block;
    padding: 0;
    color: var(--os-ink-2);
  }
}

/* 手机上行号、姓名和问题写重一些 */
.check-result .check-key {
  @media (width <= 760px) {
    font-weight: var(--os-w-medium);
    color: var(--os-ink);
  }
}

/* 行号不折行 */
.check-no {
  white-space: nowrap;
}

/* 姓名尽量不从中间断开，太长时才换行。 */
.check-result .check-name {
  word-break: keep-all;
  overflow-wrap: break-word;
}

.check-result .check-line {
  @media (width <= 760px) {
    flex-basis: 100%;
  }
}

/* 两条提醒各占一行 */
.check-hint .os-status {
  display: flex;
}

.check-quiet {
  color: var(--os-ink-2);
}

/* 没有提醒时手机上不占一行。 */
.check-result .check-quiet {
  @media (width <= 760px) {
    display: none;
  }
}

.check-result .ant-btn {
  padding-inline: 0;

  @media (width <= 760px) {
    min-height: var(--os-ctl);
  }
}
</style>
