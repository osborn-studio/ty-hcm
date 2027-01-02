<script setup lang="ts">
// 两份档案并列，不一样的行写明并加粗，核实人不能误把保留方向当作资料变更。
import type { RecordLine } from './pair';
import type { Context } from './review';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { OsStatus } from '#/components/os';

import { PersonnelTag } from '../shared';
import { comparison, text as t } from './display';

const props = defineProps<{
  context?: Context; // 仅草稿建好后提供受控原件
  here: RecordLine; // 从详情打开
  other: RecordLine; // 名册中选择
}>();
const rows = computed(() => comparison(props.here, props.other, props.context));
</script>

<template>
  <table class="roster-grid merge-pair">
    <thead>
      <tr>
        <td></td>
        <th scope="col">{{ t('here') }}</th>
        <th scope="col">{{ t('other') }}</th>
      </tr>
    </thead>
    <tbody>
      <tr
        v-for="row in rows"
        :key="row.key"
        :class="{ 'merge-differs': row.left !== row.right }"
      >
        <th scope="row">
          {{ t(row.key) }}
          <OsStatus v-if="row.left !== row.right">{{ t('differs') }}</OsStatus>
        </th>
        <td v-for="side in ['left', 'right'] as const" :key="side">
          <PersonnelTag
            v-if="row.key === 'status'"
            group="status"
            :value="row[side]"
          />
          <template v-else>{{ row[side] || $t('os.none') }}</template>
        </td>
      </tr>
    </tbody>
  </table>
  <p class="roster-hint">{{ t('diff') }}</p>
</template>

<style scoped>
/* 三列宽度固定，长号码在自己那格里换行。 */
.merge-pair {
  table-layout: fixed;
}

.merge-pair td {
  white-space: pre-line;
}

.merge-pair thead td {
  width: 128px;

  @media (width <= 760px) {
    width: 84px;
  }
}

.merge-pair tbody th {
  color: var(--os-ink-2);
}

/* 不一样的行加粗并铺浅灰底，不占用快到期的棕黄色。 */
.merge-differs td {
  font-weight: var(--os-w-bold);
  background: var(--os-sunken);
}
</style>
