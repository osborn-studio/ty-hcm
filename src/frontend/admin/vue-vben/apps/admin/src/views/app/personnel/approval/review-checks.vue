<script setup lang="ts">
// 复提交差异与逐岗核查结果。
import type { Comparison } from './comparison';

import { computed } from 'vue';

import { entryChecks, postFields, revisionKeys } from './comparison';
import Fields from './fields.vue';
import { t } from './labels';

const props = defineProps<{ detail: Comparison; entry?: boolean }>();
const changed = computed(() => revisionKeys(props.detail));
</script>

<template>
  <section v-if="changed.length > 0">
    <h3 class="mb-2 font-semibold">{{ t('revised') }}</h3>
    <a-tag v-for="field in changed" :key="field" color="blue">
      {{ t(field) }}
    </a-tag>
  </section>
  <Fields v-if="!entry" title="check" :values="entryChecks(detail)" />
  <Fields
    v-for="(post, i) in detail.posts"
    :key="i"
    title="headcount"
    :values="postFields(post)"
  />
</template>
