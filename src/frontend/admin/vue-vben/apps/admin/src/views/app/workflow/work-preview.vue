<script setup lang="ts">
// 办理前核对：要办什么、谁来审、还缺什么。确认只用服务端给的核对凭据。
import type {
  WorkAction,
  WorkPreview,
} from '#/api/composables/enterprise-workflow';

import { useI18n } from '@vben/locales';

import { Button } from 'ant-design-vue';

import { OsNotice } from '#/components/os';

import { messages } from './messages';

defineProps<{
  pending?: WorkAction; // 正要办的动作
  preview: WorkPreview; // 服务端核对结果
}>();
defineEmits<{ cancel: []; confirm: [] }>();
const { t } = useI18n({ messages, useScope: 'local' });
</script>
<template>
  <section class="work-preview" data-testid="work-preview">
    <h4>
      {{ t('preview') }} · {{ t(pending?.action || 'confirm') }} ·
      {{ preview.target }}
    </h4>
    <p v-if="preview.ruleId && preview.ruleId !== '0'">
      {{ t('rule') }} #{{ preview.ruleId }} ·
      {{ preview.reviewers?.join(' → ') }}
    </p>
    <OsNotice v-if="preview.issue" kind="bad">{{ t(preview.issue) }}</OsNotice>
    <OsNotice v-if="preview.missing?.length" kind="bad">
      {{ t('missing') }} · {{ preview.missing.join('、') }}
    </OsNotice>
    <p v-if="pending?.reason">{{ pending.reason }}</p>
    <p class="work-note">{{ t('key') }} {{ pending?.requestKey }}</p>
    <div class="work-buttons">
      <Button
        data-testid="work-confirm"
        :disabled="!preview.proof || !!preview.missing?.length"
        type="primary"
        @click="$emit('confirm')"
      >
        {{ t('confirm') }}
      </Button>
      <Button @click="$emit('cancel')">{{ t('cancel') }}</Button>
    </div>
  </section>
</template>
<style scoped>
.work-preview {
  display: flex;
  flex-direction: column;
  gap: var(--os-s2);
  padding: var(--os-s4);
  background: var(--os-sunken);
  border-radius: var(--os-r-md);
}
</style>
