<script setup lang="ts">
// 单据在别处改过：只列不一样的几项，由本人选一版。
// 不说是谁改的，可能是 HR，也可能是本人在另一台设备上改的。
import { $t } from '@vben/locales';

import { OsCard, OsNotice } from '#/components/os';

import { text } from './words';

defineProps<{
  rows: { after?: string; before?: string; label: string }[]; // 最新内容和本人填的
}>();
defineEmits<{ choose: [keep: boolean] }>();
</script>

<template>
  <OsCard v-if="rows.length > 0" :title="$t('myEntry.latest')">
    <OsNotice kind="bad">
      <strong>{{ text('conflictTitle') }}</strong>
      <div>{{ text('conflictHint') }}</div>
    </OsNotice>
    <!-- 一项一段，上面是最新内容，下面是本人填的。 -->
    <ul class="entry-conflict">
      <li v-for="row in rows" :key="row.label">
        <strong>{{ row.label }}</strong>
        <dl>
          <dt>{{ text('theirs') }}</dt>
          <dd>{{ row.before || $t('os.none') }}</dd>
          <dt>{{ text('mine') }}</dt>
          <dd>{{ row.after || $t('os.none') }}</dd>
        </dl>
      </li>
    </ul>
    <!-- 选哪一版由本人决定，两个按钮都写清结果。 -->
    <div class="entry-conflict-actions">
      <a-button @click="$emit('choose', false)">
        {{ $t('myEntry.discard') }}
      </a-button>
      <a-button type="primary" @click="$emit('choose', true)">
        {{ $t('myEntry.retain') }}
      </a-button>
    </div>
  </OsCard>
</template>

<style scoped>
.entry-conflict {
  padding: 0;
  margin: 0;
  list-style: none;
}

.entry-conflict li {
  padding: var(--os-s3) 0;
  border-bottom: var(--os-bw) solid var(--os-line);
}

/* 名称一列、内容一列，上下对齐好比较。 */
.entry-conflict dl {
  display: grid;
  grid-template-columns: 6em minmax(0, 1fr);
  gap: var(--os-s1) var(--os-s3);
  margin: var(--os-s1) 0 0;
}

.entry-conflict dt {
  color: var(--os-ink-2);
}

.entry-conflict dd {
  margin: 0;
  overflow-wrap: anywhere;
}

/* 两个按钮放不下时各占一行。 */
.entry-conflict-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  padding-top: var(--os-s3);
}
</style>
