<script lang="ts" setup>
// 没有目录权限的人落在这里：只说明情况和找谁，不放假入口。
import { useI18n } from '@vben/locales';

import { OsPage } from '#/components/os';

import { messages } from '../directory/locales';

defineOptions({ name: 'DirectoryWelcome' });
const { t } = useI18n({ messages, useScope: 'local' });
</script>
<template>
  <OsPage data-testid="no-access" :title="t('welcome')" />
</template>
