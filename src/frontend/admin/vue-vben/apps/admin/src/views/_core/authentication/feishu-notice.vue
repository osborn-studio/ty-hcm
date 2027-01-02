<script setup lang="ts">
// 登录、绑定和撤销的说明：发生了什么，下一步怎么办。飞书和 AI 工具共用。
import type { FeishuNotice } from '#/stores/feishu/notice';

import OsNotice from '#/components/os/os-notice.vue';

// 没有说明时不显示。
defineProps<{ notice?: Pick<FeishuNotice, 'next' | 'title'> }>();
</script>

<template>
  <OsNotice v-if="notice" kind="bad">
    <p class="feishu-notice-title">{{ notice.title }}</p>
    <p class="feishu-notice-next">{{ notice.next }}</p>
  </OsNotice>
</template>

<style scoped>
.feishu-notice-title {
  margin: 0;
  font-weight: var(--os-w-bold);
}

.feishu-notice-next {
  margin: var(--os-s1) 0 0;
}
</style>
