<script setup lang="ts">
// 当前主岗、兼岗、支援逐行展示，历史记录只使用同一条记录获权的地点与日期。
import type { Post } from './model';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { PersonnelHistory } from '../shared';
import { postColumns, postValue } from './model';

const props = defineProps<{
  events?: Post[]; // 倒序岗位记录
  posts?: Post[]; // 当日获权岗位
}>();
const t = (key: string) => $t(`personnelDetail.${key}`); // 岗位词典
const columns = computed(() => postColumns(props.posts ?? [])); // 按获权数据决定表头
const kinds: Record<string, string> = {
  PRIMARY: 'primary', // 主岗
  PART: 'part',
  PART_TIME: 'part',
  SECONDARY: 'part', // 兼岗
  SUPPORT: 'support',
  SECONDMENT: 'support', // 临时支援
};

// 显示实际任职类型，不从缺少的历史记录推断调店或入职。
function kind(post: Post) {
  const key = kinds[post.kind ?? ''];
  return key ? t(key) : $t('personnel.unset');
}

// 缺少日期时不补“至今”。
function cell(post: Post, key: string) {
  if (key === 'from') return post.from;
  if (key === 'lastDay') return post.from ? post.lastDay || t('present') : '';
  return postValue(post, key, $t('personnel.unset'));
}

// 变动记录只显示当时实际有权的岗位，不拼接相邻记录推断原门店。
const history = computed(() =>
  (props.events ?? []).map((post) => ({
    at: post.from,
    actor: [
      kind(post),
      cell(post, 'store'),
      cell(post, 'department'),
      cell(post, 'position'),
      post.lastDay,
    ]
      .filter(Boolean)
      .join(' · '),
    opinion: post.handler
      ? $t('personnelDetail.handler', { name: post.handler })
      : undefined,
  })),
);
</script>

<template>
  <section v-if="columns.length > 0" class="overflow-auto">
    <h3 class="mb-3 text-base font-semibold">{{ t('posts') }}</h3>
    <table class="w-full whitespace-nowrap text-left text-[13px]">
      <thead class="bg-muted">
        <tr>
          <th v-for="key in columns" :key="key" class="p-2">{{ t(key) }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="(post, i) in posts" :key="i" class="border-border border-b">
          <td v-for="key in columns" :key="key" class="p-2">
            <a-tag
              v-if="key === 'kind' && post.kind"
              :color="
                kinds[post.kind] === 'primary'
                  ? 'blue'
                  : kinds[post.kind] === 'part'
                    ? 'cyan'
                    : 'purple'
              "
            >
              {{ kind(post) }}
            </a-tag>
            <template v-else>{{ cell(post, key) }}</template>
          </td>
        </tr>
      </tbody>
    </table>
  </section>
  <PersonnelHistory :rows="history" :title="t('events')" />
</template>
