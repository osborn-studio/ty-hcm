<script setup lang="ts">
// 只有读取成功才显示空集合，失败或加载时不挂载旧内容。
import { computed } from 'vue';

import { $t } from '@vben/locales';

import OsNotice from '../../../../components/os/os-notice.vue';
import OsState from '../../../../components/os/os-state.vue';

const props = defineProps<{
  emptyText?: string; // 业务页空集合文案
  message?: string; // 已转译的失败原因和下一步
  state: 'empty' | 'failed' | 'loading' | 'ready'; // 当前读取状态
}>();
defineEmits<{ retry: [] }>();

// 收回权限和没有内容是两回事，原因是没有权限时单独写明。
const denied = computed(
  () => props.state === 'failed' && props.message === $t('personnel.denied'),
);
</script>

<template>
  <slot v-if="state === 'ready'"></slot>
  <!-- 读屏要立即听到没有权限。 -->
  <div v-else-if="denied" role="alert">
    <OsState kind="denied">
      <a-button class="mt-3" @click="$emit('retry')">
        {{ $t('personnel.retry') }}
      </a-button>
    </OsState>
  </div>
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
