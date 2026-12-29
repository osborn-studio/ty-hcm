<script setup lang="ts">
// 只按实际人数汇总，启用名单同人多行按一人计。
import { t } from './labels';

defineProps<{
  eligible: number;
  invalid: number;
  opening?: boolean;
  total: number;
}>();
</script>
<template>
  <div class="my-4 grid grid-cols-3 gap-4">
    <div
      v-for="(count, key) in { total, eligible, invalid }"
      :key="key"
      class="rounded-lg border p-4"
    >
      <div class="text-muted-foreground mb-1">
        {{ t(key === 'eligible' && opening ? 'canOpen' : key) }}
      </div>
      <strong
        class="text-2xl"
        :class="{
          'text-green-600': key === 'eligible',
          'text-red-600': key === 'invalid',
        }"
      >
        {{ t('people', { n: count }) }}
      </strong>
    </div>
  </div>
</template>
