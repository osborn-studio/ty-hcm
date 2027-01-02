<script setup lang="ts">
// 办理顺序由单据接口决定，业务页传入按公司时区显示的时间。
import { computed } from 'vue';

import { $t } from '@vben/locales';

import { personnelLabel } from '../../../../api';
import OsTimeline from '../../../../components/os/os-timeline.vue';

interface RecordRow {
  at?: string; // 时间
  action?: string; // 办理动作
  actor?: string; // 办理人
  opinion?: string; // 有权查看的意见
}
const props = defineProps<{ rows: RecordRow[]; title?: string }>();

// 动作未返回时不查名称，时间未返回时留空位，不另行推算。
const records = computed(() =>
  props.rows.map((row, key) => ({
    key,
    text: row.action ? personnelLabel('action', row.action) : '',
    time: row.at ?? '',
  })),
);
// 办理人和意见从原记录取，顺序与时间线一致。
const source = (key: number | string) => props.rows[Number(key)];
</script>

<template>
  <section v-if="rows.length > 0">
    <h3 class="personnel-history-title">
      {{ title ?? $t('personnel.history') }}
    </h3>
    <OsTimeline :label="title ?? $t('personnel.history')" :rows="records">
      <template #default="{ row }">
        <div v-if="row.text">{{ row.text }}</div>
        <div v-if="source(row.key)?.actor" class="personnel-history-note">
          {{ source(row.key)?.actor }}
        </div>
        <div v-if="source(row.key)?.opinion" class="personnel-history-note">
          {{ source(row.key)?.opinion }}
        </div>
      </template>
    </OsTimeline>
  </section>
</template>

<style scoped>
.personnel-history-title {
  margin: 0;
  font-size: 16px;
  font-weight: var(--os-w-bold);
}

/* 意见可能分段填写，保留换行。 */
.personnel-history-note {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
  white-space: pre-line;
}
</style>
