<script setup lang="ts">
// 当前主岗、兼岗、支援逐行展示，手机上一行变成一段，不横向滚动。
import type { Post } from './model';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { OsCard } from '#/components/os';

import { postColumns, postKind, postValue } from './model';

const props = defineProps<{
  posts?: Post[]; // 当日获权岗位
}>();
const t = (key: string) => $t(`personnelDetail.${key}`); // 岗位词典
const columns = computed(() => postColumns(props.posts ?? [])); // 按获权数据决定表头

// 显示实际任职类型，没收录的写未设置。
function kind(post: Post) {
  const key = postKind(post.kind);
  return key ? t(key) : $t('personnel.unset');
}

// 缺少日期时不补“至今”。
function cell(post: Post, key: string) {
  if (key === 'kind') return post.kind ? kind(post) : '';
  if (key === 'from') return post.from;
  if (key === 'lastDay') return post.from ? post.lastDay || t('present') : '';
  return postValue(post, key, $t('personnel.unset'));
}
</script>

<template>
  <OsCard v-if="columns.length > 0" :title="t('posts')">
    <table :aria-label="t('posts')" class="roster-grid roster-grid-stack">
      <thead>
        <tr>
          <th v-for="key in columns" :key="key" scope="col">{{ t(key) }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="(post, i) in posts" :key="i">
          <td v-for="key in columns" :key="key" :data-label="t(key)">
            {{ cell(post, key) || $t('os.none') }}
          </td>
        </tr>
      </tbody>
    </table>
  </OsCard>
</template>
