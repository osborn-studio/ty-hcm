<script lang="ts" setup>
import { computed } from 'vue';

import { usePreferences } from '@vben/preferences';

import { useMediaQuery } from '@vueuse/core';
import { App, ConfigProvider } from 'ant-design-vue';

import { OsToaster } from '#/components/os';
import { antdLocale } from '#/locales';
import { antdTheme } from '#/theme';

defineOptions({ name: 'App' });

const { isDark } = usePreferences();
// 与样式表里的手机宽度用同一个界线。
const isPhone = useMediaQuery('(max-width: 760px)');
const tokenTheme = computed(() => antdTheme(isDark.value, isPhone.value));
</script>

<template>
  <ConfigProvider :locale="antdLocale" :theme="tokenTheme">
    <App>
      <RouterView />
      <OsToaster />
    </App>
  </ConfigProvider>
</template>
