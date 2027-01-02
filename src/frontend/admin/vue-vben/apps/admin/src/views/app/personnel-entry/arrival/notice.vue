<script setup lang="ts">
// 不确定结果和版本变化共用原步骤的查询、重读入口。
import type { operationGuard } from './guard';

import OsNotice from '../../../../components/os/os-notice.vue';
import { t } from './display';

const props = defineProps<{ guard: ReturnType<typeof operationGuard> }>();
defineEmits<{ reload: [] }>();
const { busy, pending, conflict, error } = props.guard;
</script>

<template>
  <!-- 只有确定没办成才用问题样式，没查清和有人改过都是留意。 -->
  <OsNotice
    v-if="pending || conflict || error"
    :kind="pending || conflict ? 'warn' : 'bad'"
    role="alert"
  >
    {{ pending ? t('unknown') : error }}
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
