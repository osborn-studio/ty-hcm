<script lang="ts" setup>
import { computed, watchEffect } from 'vue';

import { usePreferences } from '@vben/preferences';

import { useMediaQuery } from '@vueuse/core';
import { App, ConfigProvider, notification } from 'ant-design-vue';

import { OsToaster } from '#/components/os';
import { antdLocale } from '#/locales';
import { antdTheme } from '#/theme';

defineOptions({ name: 'App' });

const { isDark } = usePreferences();
// 与样式表里的手机宽度用同一个界线。
const isPhone = useMediaQuery('(max-width: 760px)');
const tokenTheme = computed(() => antdTheme(isDark.value, isPhone.value));

// 通知放在顶栏下面正中，不盖住账套、新建和底部的下一步按钮。手机顶栏多一行账套。
watchEffect(() => {
  notification.config({
    placement: 'top',
    top: isPhone.value ? '108px' : '64px',
  });
});
</script>

<template>
  <ConfigProvider :locale="antdLocale" :theme="tokenTheme">
    <App>
      <RouterView />
      <OsToaster />
    </App>
  </ConfigProvider>
</template>
