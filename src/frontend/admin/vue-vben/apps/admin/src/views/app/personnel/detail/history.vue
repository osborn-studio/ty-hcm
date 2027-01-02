<script setup lang="ts">
// 岗位变动按生效日期列出，每条只用它自己获权的地点和日期，不拼接前后推断。
import type { Post } from './model';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { OsCard, OsTimeline } from '#/components/os';

import { postKind, postValue } from './model';

const props = defineProps<{
  events?: Post[]; // 后台给的倒序岗位记录
}>();
const t = (key: string) => $t(`personnelDetail.${key}`); // 岗位词典

// 类型、门店、部门、岗位连成一句，没有权限的那项不占位。
function place(post: Post) {
  const key = postKind(post.kind);
  const unset = $t('personnel.unset');
  return [
    key ? t(key) : unset,
    ...['store', 'department', 'position'].map((field) =>
      postValue(post, field, unset),
    ),
  ]
    .filter(Boolean)
    .join(' · ');
}

// 结束日期和经办人写在第二行，都没有时不留空行。
const rows = computed(() =>
  (props.events ?? []).map((post, index) => ({
    key: index,
    note: [
      post.lastDay && `${t('lastDay')} ${post.lastDay}`,
      post.handler && $t('personnelDetail.handler', { name: post.handler }),
    ]
      .filter(Boolean)
      .join(' · '),
    text: place(post),
    time: post.from || $t('os.none'),
  })),
);
</script>

<template>
  <OsCard v-if="rows.length > 0" :title="t('events')">
    <OsTimeline :label="t('events')" :rows="rows" />
    <p class="roster-hint">{{ $t('osRoster.history') }}</p>
  </OsCard>
</template>
