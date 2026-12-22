<script setup lang="ts">
// 变更输入和影响确认分开渲染，确认时不保留可编辑控件。
import type { HcmRoleImpact } from '#/api';
import type { TemplateImpact } from '#/api/composables/enterprise-roles';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { Alert, Button } from 'ant-design-vue';

import { messages } from './definition-messages';

const props = defineProps<{
  busy: boolean; // 请求中阻止重复提交
  danger?: boolean; // 不可逆动作
  impact?: HcmRoleImpact | TemplateImpact; // 真实影响
  issue: string; // 表单或服务端错误
}>();
const emit = defineEmits<{ back: []; cancel: []; confirm: []; preview: [] }>();
const { t } = useI18n({ messages, useScope: 'local' });
// 始终以十进制原文展示来自服务端的统计。
const counts = computed(() => {
  const data = props.impact;
  if (!data) return {};
  const common = {
    members: data.members,
    rules: data.rules,
    tasks: data.tasks,
  };
  return 'books' in data
    ? { ...common, books: data.books, ranges: data.ranges }
    : common;
});
</script>
<template>
  <section v-if="impact" data-testid="role-impact" aria-live="polite">
    <p class="my-3">{{ t('review') }}</p>
    <dl class="mb-4 grid grid-cols-3 gap-3 rounded-lg border p-4">
      <div v-for="(value, key) in counts" :key="key">
        <dt class="text-muted-foreground text-xs">{{ t(String(key)) }}</dt>
        <dd class="mt-1 break-all text-lg font-semibold tabular-nums">
          {{ value ?? '—' }}
        </dd>
      </div>
    </dl>
    <slot name="summary"></slot>
  </section>
  <div v-else><slot></slot></div>
  <Alert
    v-if="issue"
    show-icon
    class="my-3"
    data-testid="role-issue"
    type="warning"
    :message="t(issue)"
  />
  <!-- 返回即废弃旧预览，重试仅重放原命令。 -->
  <footer
    class="bg-card sticky bottom-0 z-10 mt-5 flex flex-wrap justify-end gap-2 border-t py-3"
  >
    <Button data-testid="role-cancel" :disabled="busy" @click="emit('cancel')">
      {{ t('cancel') }}
    </Button>
    <template v-if="impact">
      <Button
        data-testid="role-back"
        :disabled="busy || issue === 'retry'"
        @click="emit('back')"
      >
        {{ t('back') }}
      </Button>
      <Button
        type="primary"
        data-testid="role-confirm"
        :loading="busy"
        :danger="danger"
        :disabled="issue === 'blocked'"
        @click="emit('confirm')"
      >
        {{ t(issue === 'retry' ? 'retrySave' : 'confirm') }}
      </Button>
    </template>
    <Button
      v-else
      type="primary"
      data-testid="role-preview"
      :loading="busy"
      :disabled="issue === 'stale'"
      @click="emit('preview')"
    >
      {{ t('preview') }}
    </Button>
  </footer>
</template>
