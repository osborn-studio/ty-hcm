<script setup lang="ts">
// 不确定结果和版本变化共用原步骤的查询、重读入口。
import type { operationGuard } from './guard';

import { t } from './display';

const props = defineProps<{ guard: ReturnType<typeof operationGuard> }>();
defineEmits<{ reload: [] }>();
const { busy, pending, conflict, error } = props.guard;
</script>

<template>
  <div
    v-if="pending || conflict || error"
    class="my-3 rounded border border-orange-300 p-3"
    role="alert"
  >
    {{ pending ? t('unknown') : conflict ? t('changed') : error }}
    <a-button v-if="pending" type="link" :loading="busy" @click="guard.query">
      {{ t('query') }}
    </a-button>
    <a-button
      v-else-if="conflict"
      type="link"
      :loading="busy"
      @click="$emit('reload')"
    >
      {{ t('latest') }}
    </a-button>
  </div>
</template>
