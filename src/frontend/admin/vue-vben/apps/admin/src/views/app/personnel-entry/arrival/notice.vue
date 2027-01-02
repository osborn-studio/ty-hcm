<script setup lang="ts">
// 不确定结果和版本变化共用原步骤的查询、重读入口。
import type { operationGuard } from './guard';

import { computed } from 'vue';

import OsNotice from '../../../../components/os/os-notice.vue';
import { t } from './display';

const props = defineProps<{
  caseId?: string; // 结果一直未明时供管理员找到原单
  guard: ReturnType<typeof operationGuard>;
}>();
defineEmits<{ reload: [] }>();
const { busy, pending, stalled, conflict, error } = props.guard;
// 刚中断时先等结果，等久了写明单据还在、不要重复办理、该找谁。
const waiting = computed(() =>
  stalled.value ? t('stalled', { id: props.caseId ?? '' }) : t('unknown'),
);
</script>

<template>
  <!-- 只有确定没办成才用问题样式，没查清和有人改过都是留意。 -->
  <OsNotice
    v-if="pending || conflict || error"
    :kind="pending || conflict ? 'warn' : 'bad'"
    role="alert"
  >
    {{ pending ? waiting : error }}
    <template #action>
      <a-button v-if="pending" :loading="busy" @click="guard.query">
        {{ t('query') }}
      </a-button>
      <a-button v-else-if="conflict" :loading="busy" @click="$emit('reload')">
        {{ t('latest') }}
      </a-button>
    </template>
  </OsNotice>
</template>
