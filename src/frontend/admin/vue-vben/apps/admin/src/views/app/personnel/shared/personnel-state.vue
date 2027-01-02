<script setup lang="ts">
// 只有读取成功才显示空集合，失败或加载时不挂载旧内容。
import { $t } from '@vben/locales';

import OsNotice from '../../../../components/os/os-notice.vue';
import OsState from '../../../../components/os/os-state.vue';

defineProps<{
  emptyText?: string; // 业务页空集合文案
  message?: string; // 已转译的失败原因和下一步
  state: 'empty' | 'failed' | 'loading' | 'ready'; // 当前读取状态
}>();
defineEmits<{ retry: [] }>();
</script>

<template>
  <slot v-if="state === 'ready'"></slot>
  <!-- 原因已按错误类别转译，不再另猜是不是断网。 -->
  <OsNotice v-else-if="state === 'failed'" kind="bad">
    {{ message || $t('personnel.failed') }}
    <template #action>
      <a-button @click="$emit('retry')">{{ $t('personnel.retry') }}</a-button>
    </template>
  </OsNotice>
  <OsState v-else-if="state === 'loading'" kind="loading" />
  <!-- 读屏在查询结束后能听到没有结果。 -->
  <div v-else role="status">
    <OsState kind="empty" :title="emptyText || $t('personnel.empty')" />
  </div>
</template>
