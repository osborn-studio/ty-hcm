<script setup lang="ts">
// 核对结果和逐岗编制。入职单的核对结果已经放进要点，这里不重复。
import type { Comparison } from './comparison';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import Block from './block.vue';
import { entryChecks, postFields } from './comparison';
import Fields from './fields.vue';

const props = defineProps<{ detail: Comparison; entry?: boolean }>();
const posts = computed(() =>
  (props.detail.posts ?? []).map((post) => postFields(post)),
);
</script>

<template>
  <Fields v-if="!entry" title="check" :values="entryChecks(detail)" />
  <Block
    v-if="posts.length > 0"
    :title="$t('osEntry.approval.seats')"
    layout="lines"
  >
    <Fields v-for="(post, i) in posts" :key="i" :values="post" />
  </Block>
</template>
