<script setup lang="ts">
// 清单没有行时写清原因：没有权限、没读到、确实没有，三种说法不同。
import { computed } from 'vue';

import { $t } from '@vben/locales';

import { Button } from 'ant-design-vue';

import { OsNotice, OsState } from '#/components/os';

const props = defineProps<{
  empty: string; // 确实没有时的说法
  message?: string; // 已转译的失败原因
}>();
defineEmits<{ retry: [] }>();

// 人事接口没有权限时统一返回这一句。
const denied = computed(() => props.message === $t('personnel.denied'));
</script>
<template>
  <div class="ticket-state">
    <OsState v-if="denied" kind="denied">
      <!-- 权限可能刚恢复，留一个重新核对的入口。 -->
      <Button class="mt-3" data-testid="ticket-retry" @click="$emit('retry')">
        {{ $t('personnel.retry') }}
      </Button>
    </OsState>
    <OsNotice v-else-if="message" kind="bad">
      {{ message }}
      <template #action>
        <Button data-testid="ticket-retry" @click="$emit('retry')">
          {{ $t('personnel.retry') }}
        </Button>
      </template>
    </OsNotice>
    <!-- 查询结束后读屏能听到没有结果。 -->
    <div v-else role="status"><OsState kind="empty" :title="empty" /></div>
  </div>
</template>
<style scoped>
.ticket-state {
  width: 100%;
  text-align: left;
  white-space: normal;
}
</style>
