<script setup lang="ts">
// 待核授权入口，按钮和打开关闭的规则与待核对应共用。
import { reactive, ref } from 'vue';

import { useI18n } from '@vben/locales';

import { messages } from './hold-messages';
import { HoldSession } from './hold-session';
import HoldsDrawer from './holds-drawer.vue';
import ReviewEntry from './review-entry.vue';

defineProps<{ actor: number }>();
const emit = defineEmits<{ saved: [] }>();
const { t } = useI18n({ messages, useScope: 'local' });
const session = reactive(new HoldSession()) as HoldSession;
const entry = ref<InstanceType<typeof ReviewEntry>>();
// 目录页在授权抽屉关闭后重新计数。
defineExpose({ count: () => entry.value?.count() });
</script>
<template>
  <ReviewEntry
    ref="entry"
    :label="t('holds')"
    name="holds"
    :session="session"
    @saved="emit('saved')"
  >
    <template #default="{ close }">
      <HoldsDrawer :actor="actor" :session="session" @close="close" />
    </template>
  </ReviewEntry>
</template>
