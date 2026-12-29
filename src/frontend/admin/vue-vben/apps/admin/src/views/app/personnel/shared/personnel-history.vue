<script setup lang="ts">
// 办理顺序由单据接口决定，业务页传入按公司时区显示的时间。
import { $t } from '@vben/locales';

import PersonnelTag from './personnel-tag.vue';

interface RecordRow {
  at?: string; // 时间
  action?: string; // 办理动作
  actor?: string; // 办理人
  opinion?: string; // 有权查看的意见
}
defineProps<{ rows: RecordRow[]; title?: string }>();
</script>

<template>
  <section v-if="rows.length > 0">
    <h3 class="mb-3 font-semibold">{{ title ?? $t('personnel.history') }}</h3>
    <ol class="m-0 pl-1">
      <li
        v-for="(row, i) in rows"
        :key="i"
        class="border-border relative border-l-2 pb-[18px] pl-5 last:border-transparent last:pb-0"
      >
        <span
          class="border-primary bg-card absolute -left-1.5 top-1.5 size-2.5 rounded-full border-[3px]"
        ></span>
        <time
          v-if="row.at"
          class="text-muted-foreground inline-block min-w-24 pr-2"
        >
          {{ row.at }}
        </time>
        <PersonnelTag group="action" :value="row.action" />
        <div class="mt-1 whitespace-pre-wrap break-words sm:ml-24">
          <span v-if="row.actor" class="mr-4">{{ row.actor }}</span>
          <span v-if="row.opinion">{{ row.opinion }}</span>
        </div>
      </li>
    </ol>
  </section>
</template>
