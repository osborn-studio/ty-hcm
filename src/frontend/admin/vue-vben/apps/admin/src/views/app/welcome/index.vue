<script lang="ts" setup>
import { Page } from '@vben/common-ui';
import { useI18n } from '@vben/locales';

import { Result } from 'ant-design-vue';

import { messages } from '../directory/locales';

defineOptions({ name: 'DirectoryWelcome' });
const { t } = useI18n({ messages, useScope: 'local' });
</script>
<template>
  <Page>
    <Result
      class="bg-card rounded-lg"
      data-testid="no-access"
      status="info"
      :title="t('welcome')"
    />
  </Page>
</template>
