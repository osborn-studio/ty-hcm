<script setup lang="ts">
// 用户页的待核对应入口，按钮和打开关闭的规则与待核授权共用。
import { reactive, ref } from 'vue';

import { useI18n } from '@vben/locales';

import ReviewEntry from '../access/review-entry.vue';
import { LinkSession } from './link-session';
import LinksDrawer from './links-drawer.vue';
import { messages } from './messages';

const emit = defineEmits<{ saved: [] }>();
const { t } = useI18n({ messages, useScope: 'local' });
const session = reactive(new LinkSession()) as LinkSession;
const entry = ref<InstanceType<typeof ReviewEntry>>();
// 提交后由用户页重新计数，或直接打开清单。
defineExpose({
  count: () => entry.value?.count(),
  open: () => entry.value?.open(),
});
</script>
<template>
  <!-- 抽屉只在打开时建立，关掉后不留资料。 -->
  <ReviewEntry
    ref="entry"
    :label="t('links')"
    name="links"
    :session="session"
    @saved="emit('saved')"
  >
    <template #default="{ close }">
      <LinksDrawer :session="session" @close="close" />
    </template>
  </ReviewEntry>
</template>
