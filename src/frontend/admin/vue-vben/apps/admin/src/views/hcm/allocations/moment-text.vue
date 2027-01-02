<script lang="ts" setup>
// 一个时刻：界面显示本地时间和时区，原始时刻留在标签里供核对。
import { computed } from 'vue';

import { $t } from '@vben/locales';

import { momentText } from './show';

const props = defineProps<{
  /** 没有时刻时写什么，默认写没有记录。 */
  empty?: string;
  /** 服务端给的时刻原文。 */
  value?: string;
}>();

const text = computed(() => momentText(props.value));
</script>

<template>
  <time v-if="text" :datetime="value">{{ text }}</time>
  <span v-else>{{ empty || $t('os.none') }}</span>
</template>
