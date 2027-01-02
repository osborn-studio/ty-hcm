<script lang="ts" setup>
import { computed } from 'vue';

import { AuthPageLayout } from '@vben/layouts';
import { preferences } from '@vben/preferences';

import { $t } from '#/locales';
import { useFeishuPhone } from '#/stores/feishu/phone';

// 飞书手机的标题栏已经写着应用名，页面里不再放标志和名字。
const inside = useFeishuPhone();
const appName = computed(() => (inside.value ? '' : preferences.app.name));
const logo = computed(() => (inside.value ? '' : preferences.logo.source));
</script>

<template>
  <AuthPageLayout
    class="auth"
    :app-name="appName"
    :logo="logo"
    :page-description="$t('page.auth.description')"
    :page-title="preferences.app.name"
  />
</template>

<style scoped>
/* 框架登录表单的控件偏小。手机上撑到点得准，输入框字够大，系统才不会自动放大页面。 */
@media (width <= 760px) {
  .auth :deep(:is(button, input:not([type='checkbox']))) {
    min-width: var(--os-ctl);
    min-height: var(--os-ctl);
  }

  .auth :deep(input) {
    font-size: var(--os-t-md);
  }
}
</style>
