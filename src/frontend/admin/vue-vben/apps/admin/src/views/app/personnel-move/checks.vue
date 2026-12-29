<script setup lang="ts">
// 经办与终审共用逐岗日期、原止日、缺额和锁定说明。
import type { Comparison } from '../personnel/approval/comparison';
import type { Pay } from './review';

import { computed } from 'vue';

import { Alert as AAlert } from 'ant-design-vue';

import { personnelLabel } from '#/api';

import { postFields } from '../personnel/approval/comparison';
import { deskTime } from '../personnel/approval/desk';
import Fields from '../personnel/approval/fields.vue';
import { PersonnelCompare, PersonnelHistory } from '../personnel/shared';
import { t } from './presentation';
import { comparisonRows } from './review';
import { problems } from './rules';

const props = defineProps<{
  detail: Comparison & { conflicts?: string[] }; // 当前版本核查
  pay?: Pay; // 单独获准的前后工资
  zone?: string; // 公司时区
}>();
const result = computed(() => problems(props.detail));
const rows = computed(() =>
  comparisonRows(props.detail, props.pay, t).map((row) => {
    if (row.label !== t('status')) return row;
    return {
      ...row,
      before: row.before && personnelLabel('status', row.before),
      after: row.after && personnelLabel('status', row.after),
    };
  }),
);
const records = computed(
  () =>
    props.detail.records?.map((r) => ({
      ...r,
      at: deskTime(r.at, props.zone),
    })) ?? [],
);
</script>
<template>
  <PersonnelCompare :rows="rows" />
  <p v-if="detail.reason" class="whitespace-pre-wrap break-words">
    {{ t('reasonTitle') }}　{{ detail.reason }}
  </p>
  <Fields
    v-for="(post, i) in detail.posts"
    :key="i"
    title="headcount"
    :values="postFields(post)"
  />
  <!-- 缺额逐行说明首末日，不合成笼统的不可提交。 -->
  <AAlert
    v-for="(p, i) in result.shortages"
    :key="i"
    type="error"
    :message="
      t('short', {
        store: p.store ?? '',
        position: p.position ?? '',
        first: p.first ?? '',
        last: p.last ?? t('ongoing'),
        count: p.shortage ?? 0,
      })
    "
  />
  <AAlert
    v-for="item in detail.conflicts"
    :key="item"
    type="error"
    :message="item"
  />
  <p v-if="detail.numberCheck">
    {{ t('numberCheck') }}　{{ detail.numberCheck }}
  </p>
  <p v-if="detail.lockCheck">{{ t('lockCheck') }}　{{ detail.lockCheck }}</p>
  <AAlert
    v-if="detail.lockCheck === '锁定期冲突'"
    type="warning"
    show-icon
    :message="t('locked')"
  />
  <PersonnelHistory :rows="records" />
</template>
