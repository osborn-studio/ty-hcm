<script setup lang="ts">
// 没有办成时的说明：内容还在不在、接下来点哪里。
import { $t } from '@vben/locales';

import { OsNotice } from '#/components/os';

import { text } from './words';

defineProps<{
  busy: boolean; // 正在查询或再送
  message: string; // 出了什么事
  pending: boolean; // 结果还没查清
  unsent: boolean; // 已查明没有送到
}>();
defineEmits<{ lookup: []; resend: [] }>();
</script>

<template>
  <OsNotice v-if="message" class="entry-trouble" kind="bad">
    {{ message }}
    <template v-if="pending" #action>
      <a-button v-if="unsent" :loading="busy" @click="$emit('resend')">
        {{ text('resend') }}
      </a-button>
      <a-button v-else :loading="busy" @click="$emit('lookup')">
        {{ $t('myEntry.query') }}
      </a-button>
    </template>
  </OsNotice>
</template>

<style scoped>
/* 手机上按钮排到说明下面，不把文字挤窄。 */
.entry-trouble {
  @media (width <= 760px) {
    flex-wrap: wrap;
  }
}

.entry-trouble > :deep(.ant-btn) {
  @media (width <= 760px) {
    flex: 1 1 100%;
  }
}
</style>
