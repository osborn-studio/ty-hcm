<script setup lang="ts">
// 已通过的项目：保留原结论、核验人和时间，沿用项仅可按授权退回。
import type { Drafts, Evidence, Item, View } from './decision';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { returnEligible } from './decision';
import { choose, field, label, reviewRow, verificationTime } from './display';

const props = defineProps<{
  busy?: boolean; // 受理期间锁住输入
  draft: Drafts; // 与待核项共用一份草稿
  items: Item[]; // 已通过的项目
  seen: Evidence; // 原件展示回执
  view: Partial<View>; // 本次核验投影
}>();
// 时间单独算好，单元格里只有时间，不带换行和空格。
const rows = computed(() =>
  props.items.map((item) => ({
    ...reviewRow(item, props.view, props.draft),
    time: verificationTime(item.decidedAt, props.view.zone) || $t('os.none'),
  })),
);
// 只有返回了核验人时才显示这一列。
const reviewers = computed(() => props.items.some((item) => item.reviewer));
// 有整单退回动作且至少一项允许退回时才显示操作列。
const returnable = computed(
  () =>
    props.view.actions?.includes('RETURN_FIELDS') &&
    props.items.some((item) => item.canReturn),
);
const headers = computed(() => [
  'item',
  'content',
  'compare',
  ...(reviewers.value ? ['reviewer'] : []),
  'reviewedAt',
  ...(returnable.value ? ['note'] : []),
]);
</script>
<template>
  <section class="passed">
    <h2>{{ label('passed') }}</h2>
    <table>
      <thead>
        <tr>
          <th v-for="header in headers" :key="header" scope="col">
            {{ label(header) }}
          </th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="row in rows" :key="row.key">
          <th scope="row">{{ field(row.key) }}</th>
          <td class="passed-wide">
            {{ row.value || $t('os.none') }}
            <div v-if="row.item.explanation" class="passed-sub">
              {{ row.item.explanation }}
            </div>
          </td>
          <td>{{ row.text }}</td>
          <td v-if="reviewers">{{ row.item.reviewer || $t('os.none') }}</td>
          <td>{{ row.time }}</td>
          <!-- 撤选退回时一并清空写给员工的原因。 -->
          <td v-if="returnable" class="passed-wide">
            <template v-if="row.item.canReturn">
              <label class="passed-return">
                <input
                  type="checkbox"
                  :checked="row.data.choice === 'return'"
                  :disabled="busy || !returnEligible(row.item, seen)"
                  @change="
                    choose(row.data, row.data.choice ? undefined : 'return')
                  "
                />
                {{ label('return') }}
              </label>
              <div v-if="!returnEligible(row.item, seen)" class="passed-sub">
                {{ label('photoRequired') }}
              </div>
              <a-input
                v-if="row.data.choice === 'return'"
                v-model:value="row.data.note"
                aria-required="true"
                :disabled="busy"
                :maxlength="500"
                :aria-label="label('note')"
                :placeholder="label('note')"
              />
            </template>
          </td>
        </tr>
      </tbody>
    </table>
  </section>
</template>
<style scoped>
.passed {
  min-width: 0;
  padding: var(--os-s4) 20px;
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);

  @media (width <= 760px) {
    padding: var(--os-s3) var(--os-s4);
  }
}

.passed h2 {
  margin: 0 0 var(--os-s2);
  font-size: 16px;
  font-weight: var(--os-w-bold);
}

.passed table {
  width: 100%;
  table-layout: fixed;
  border-spacing: 0;
  border-collapse: collapse;
}

/* 手机上一项占两三行，列名只给读屏。 */
.passed table,
.passed tbody {
  @media (width <= 760px) {
    display: block;
  }
}

.passed thead {
  @media (width <= 760px) {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
}

.passed tr {
  @media (width <= 760px) {
    display: flex;
    flex-wrap: wrap;
    gap: 2px var(--os-s3);
    padding: var(--os-s2) 0;
    border-bottom: var(--os-bw) solid var(--os-line);
  }
}

.passed th,
.passed td {
  padding: 10px var(--os-s3) 10px 0;
  text-align: left;
  overflow-wrap: anywhere;
  vertical-align: top;
  border-bottom: var(--os-bw) solid var(--os-line);

  @media (width <= 760px) {
    padding: 0;
    border-bottom: 0;
  }
}

.passed thead th {
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-medium);
  color: var(--os-ink-2);
}

.passed tbody th {
  font-weight: var(--os-w-bold);
}

/* 内容和退回各占一整行，比对、核验人和时间排在一行。 */
.passed tbody th,
.passed .passed-wide {
  @media (width <= 760px) {
    flex: 1 0 100%;
  }
}

.passed td:empty {
  @media (width <= 760px) {
    display: none;
  }
}

.passed-sub {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.passed-return {
  display: inline-flex;
  gap: var(--os-s2);
  align-items: center;

  @media (width <= 760px) {
    min-height: var(--os-ctl);
  }
}

.passed-return input {
  width: 18px;
  height: 18px;
  accent-color: var(--os-action);
}
</style>
