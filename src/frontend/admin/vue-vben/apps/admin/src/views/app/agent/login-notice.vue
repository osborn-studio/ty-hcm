<script setup lang="ts">
// 短码允许页的失败说明。要到「AI 工具」页处理的，直接给入口。
import type { AgentNotice } from '#/stores/agent/notice';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { Button as AButton } from 'ant-design-vue';

import FeishuNotice from '#/views/_core/authentication/feishu-notice.vue';

const props = defineProps<{ notice?: AgentNotice }>(); // 没有说明时不显示
defineEmits<{ tools: [] }>();
// 数量满了要先撤销，结果不明要去核对。
const elsewhere = computed(() =>
  ['AGENT_TOKEN_LIMIT', 'OUTCOME_LOST'].includes(props.notice?.reason ?? ''),
);
</script>

<template>
  <div v-if="notice" class="login-notice">
    <!-- 说明条和飞书登录共用一份。 -->
    <FeishuNotice :notice="notice" />
    <!-- 要去「AI 工具」页才能处理的，给出入口。 -->
    <AButton v-if="elsewhere" @click="$emit('tools')">
      {{ $t('agent.login.openTools') }}
    </AButton>
  </div>
</template>
<style scoped>
.login-notice {
  display: grid;
  gap: var(--os-s3);
  justify-items: start;
}

/* 说明条占满宽度，按钮保持原宽。 */
.login-notice > :first-child {
  width: 100%;
}
</style>
