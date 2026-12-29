<script setup lang="ts">
// 只有读取成功才显示空集合，失败或加载时不挂载旧内容。
import { $t } from '@vben/locales';

defineProps<{
  emptyText?: string; // 业务页空集合文案
  message?: string; // 已转译的失败原因和下一步
  state: 'empty' | 'failed' | 'loading' | 'ready'; // 当前读取状态
}>();
defineEmits<{ retry: [] }>();
</script>

<template>
  <slot v-if="state === 'ready'"></slot>
  <div
    v-else
    class="text-muted-foreground py-8 text-center"
    :role="state === 'failed' ? 'alert' : 'status'"
  >
    <template v-if="state === 'failed'">
      {{ message || $t('personnel.failed') }}
      <a-button type="link" @click="$emit('retry')">
        {{ $t('personnel.retry') }}
      </a-button>
    </template>
    <template v-else-if="state === 'loading'">
      {{ $t('personnel.loading') }}
    </template>
    <template v-else>{{ emptyText || $t('personnel.empty') }}</template>
  </div>
</template>
