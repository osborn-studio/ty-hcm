<script setup lang="ts">
// 一份授权先说清三件事：能做什么、能看谁、到什么时候。有起点、来源、理由的再接在后面。
import { computed } from 'vue';

import { $t } from '@vben/locales';

import { OsFacts } from '#/components/os';

/** 一项内容。一行写不清时传几行。 */
type GrantText = readonly string[] | string;

const props = defineProps<{
  /** 能做什么，写业务事项名称。 */
  can?: GrantText;
  /** 业务日期首尾。不传就不显示这一行。 */
  days?: GrantText;
  /** 从什么时候开始。不传就不显示这一行。 */
  from?: GrantText;
  /** 为什么给。不传就不显示这一行。 */
  reason?: GrantText;
  /** 什么时候撤销、为什么撤销。不传就不显示这一行。 */
  revoked?: GrantText;
  /** 从哪来，角色还是个人授权。不传就不显示这一行。 */
  source?: GrantText;
  /** 到什么时候。 */
  until?: GrantText;
  /** 能看谁，写组织、门店或人员范围。 */
  who?: GrantText;
}>();

// 前三件事永远都在，其余按固定顺序接在后面。
const required = new Set(['can', 'until', 'who']);
const order = [
  ['can', 'osAccess.grant.can'],
  ['who', 'osAccess.grant.who'],
  ['from', 'osAccess.grant.from'],
  ['until', 'osAccess.grant.until'],
  ['days', 'osAccess.access.days'],
  ['source', 'osAccess.grant.source'],
  ['reason', 'osAccess.grant.reason'],
  ['revoked', 'osAccess.access.revoked'],
] as const;

/** 拆成一行一行，空行不算内容。 */
function lines(value?: GrantText) {
  const list = typeof value === 'string' ? [value] : (value ?? []);
  return list.filter(Boolean);
}
const rows = computed(() =>
  order
    .filter(([key]) => required.has(key) || props[key] !== undefined)
    .map(([key, label]) => ({
      key,
      label: $t(label),
      lines: lines(props[key]),
    })),
);
</script>
<template>
  <OsFacts :rows="rows" class="grant-facts">
    <template v-for="row in rows" :key="row.key" #[row.key]>
      <div class="grant-lines">
        <p v-for="line in row.lines" :key="line">{{ line }}</p>
        <!-- 一行内容都没有时写明，不留空。 -->
        <p v-if="row.lines.length === 0">{{ $t('os.none') }}</p>
      </div>
    </template>
  </OsFacts>
</template>
<style scoped>
/* 两边行高一致，名称和内容才在同一条线上。 */
.grant-facts {
  line-height: var(--os-lh);
}

/* 短内容靠右对齐，长内容折行后从左读。 */
.grant-lines {
  display: grid;
  justify-items: end;
}

.grant-lines p {
  margin: 0;
  text-align: start;
  white-space: pre-wrap;
}
</style>
