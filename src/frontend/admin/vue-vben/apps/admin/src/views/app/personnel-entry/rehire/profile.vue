<script setup lang="ts">
// 图21只读原档，原岗位不设为新任职的默认值。
import type { Former } from './binding';

import { t } from '../intake/labels';

defineProps<{ former: Former }>();
</script>
<template>
  <section class="rounded-md border bg-blue-50 p-3 text-blue-950">
    {{ former.profile.name }} {{ t('prior') }} {{ t('otherJob') }}
    {{ t('account') }}
  </section>
  <a-card
    v-if="Object.keys(former.profile).length > 0 || former.reenter.length > 0"
    :title="t('profile')"
  >
    <div class="grid gap-5 md:grid-cols-2">
      <div v-for="(value, key) in former.profile" :key="key">
        <b class="mr-4">{{ t(String(key)) }}</b>
        {{ value }}
      </div>
    </div>
    <p v-for="key in former.reenter" :key="key" class="my-2 text-orange-700">
      {{ t(key) }}
    </p>
  </a-card>
  <a-card v-if="Object.keys(former.history).length > 0">
    <template #title>
      {{ t('history') }}
      <small class="text-muted-foreground ml-3 font-normal">{{
        t('reference')
      }}</small>
    </template>
    <div class="grid gap-5 md:grid-cols-3">
      <div v-for="(value, key) in former.history" :key="key">
        <b class="mr-4">{{ t(String(key)) }}</b>
        {{ value }}
      </div>
    </div>
    <p class="text-muted-foreground mb-0 mt-4">{{ t('numberHint') }}</p>
    <p v-if="former.history.lastDay">
      {{ t('after', { day: former.history.lastDay }) }}
    </p>
  </a-card>
</template>
