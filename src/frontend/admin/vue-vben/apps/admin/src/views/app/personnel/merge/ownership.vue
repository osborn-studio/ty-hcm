<script setup lang="ts">
// 图 39 两个归属列，单条记录只能退回原档。
import type { Original, Pair } from './pair';

import { $t } from '@vben/locales';

import { Radio as ARadio } from 'ant-design-vue';

import { OsStatus } from '#/components/os';

import { text as t } from './display';
import { workPeriod } from './review';

defineProps<{ pair: Pair; rows: Original[] }>();
const chosen = defineModel<Record<string, string>>({ required: true }); // 逐项人工勾选

// 只显示原工号，不以不透明定位作为标题。
function numbers(rows: Original[], side: string) {
  return [
    ...new Set(rows.filter((row) => row.side === side).map((row) => row.staff)),
  ].join(' / ');
}
</script>

<template>
  <p>{{ t('splitHint') }}</p>
  <table class="roster-grid roster-grid-stack">
    <thead>
      <tr>
        <th scope="col">{{ t('record') }}</th>
        <th scope="col">{{ t('time') }}</th>
        <th v-for="side in ['FROM', 'TO']" :key="side" scope="col">
          {{ t('owner') }} {{ numbers(rows, side) }}
        </th>
      </tr>
    </thead>
    <tbody>
      <tr v-for="(row, i) in rows" :key="row.key">
        <td :data-label="t('record')">
          <div>
            <!-- 归属清单的姓名可能相同，保留每条记录类型和序号。 -->
            {{ row.account ? t('account') : t('job') }}
            {{ row.account || i + 1 }}
            <span v-if="row.label"> · {{ row.label }}</span>
            <p
              v-if="chosen[row.key] && chosen[row.key] !== row.side"
              role="alert"
            >
              <OsStatus kind="bad">
                {{ $t('personnelMerge.wrong', { staff: row.staff }) }}
              </OsStatus>
            </p>
          </div>
        </td>
        <td :data-label="t('time')">
          {{ row.job && workPeriod(row.job, $t('personnelDetail.present')) }}
        </td>
        <td
          v-for="side in ['FROM', 'TO']"
          :key="side"
          :data-label="`${t('owner')} ${numbers(rows, side)}`"
        >
          <ARadio
            :name="row.key"
            :checked="chosen[row.key] === side"
            :aria-label="t('owner') + numbers(rows, side)"
            @change="chosen[row.key] = side"
          />
        </td>
      </tr>
    </tbody>
  </table>
  <p>{{ t('splitAfter') }}</p>
</template>

<style scoped>
/* 手机上每个选项占一行，够手指点。 */
.roster-grid :deep(.ant-radio-wrapper) {
  align-items: center;
  min-width: var(--os-ctl-s);
  min-height: var(--os-ctl-s);

  @media (width <= 760px) {
    justify-content: flex-end;
    margin-inline-end: 0;
  }
}
</style>
