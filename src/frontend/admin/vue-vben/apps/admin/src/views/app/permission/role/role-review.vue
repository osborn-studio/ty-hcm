<script setup lang="ts">
// 变更输入和影响确认分开渲染，确认时不保留可编辑控件。
import type { HcmRoleImpact } from '#/api';
import type { TemplateImpact } from '#/api/composables/enterprise-roles';

import { computed, nextTick, ref, watch } from 'vue';

import { $t, useI18n } from '@vben/locales';

import { Button } from 'ant-design-vue';

import { OsFacts, OsNotice } from '#/components/os';

import { messages } from './definition-messages';

const props = defineProps<{
  busy: boolean; // 请求中阻止重复提交
  danger?: boolean; // 不可逆动作
  impact?: HcmRoleImpact | TemplateImpact; // 真实影响
  issue: string; // 表单或服务端错误
  label?: string; // 确认按钮写动作和对象
}>();
const emit = defineEmits<{ back: []; cancel: []; confirm: []; preview: [] }>();
const { t } = useI18n({ messages, useScope: 'local' });
// 核对内容比表单长，出现时把焦点带到开头，先看到影响再看到按钮。
const panel = ref<HTMLElement>();
watch(
  () => props.impact,
  async (impact) => {
    if (!impact) return;
    await nextTick();
    // 内容比屏幕高时，浏览器自己会停在中间，所以单独滚到开头。
    panel.value?.focus({ preventScroll: true });
    panel.value?.scrollIntoView?.({ block: 'start' });
  },
);
// 始终以十进制原文展示来自服务端的统计，缺少的写没有读到，不当成 0。
const counts = computed(() => {
  const data = props.impact;
  if (!data) return [];
  const common = {
    members: data.members,
    rules: data.rules,
    tasks: data.tasks,
  };
  const all =
    'books' in data
      ? { ...common, books: data.books, ranges: data.ranges }
      : common;
  return Object.entries(all).map(([key, value]) => ({
    key,
    label: t(key),
    value: value ?? $t('osAccess.role.unread'),
  }));
});
</script>
<template>
  <section
    v-if="impact"
    ref="panel"
    aria-live="polite"
    class="role-panel space-y-4"
    data-testid="role-impact"
    tabindex="-1"
  >
    <p class="access-hint">{{ t('review') }}</p>
    <!-- 先写会改什么，再写牵涉多少人和事。 -->
    <slot name="summary"></slot>
    <OsFacts :rows="counts" class="access-box" />
  </section>
  <div v-else><slot></slot></div>
  <OsNotice v-if="issue" class="my-3" data-testid="role-issue" kind="bad">
    {{ t(issue) }}
  </OsNotice>
  <!-- 返回即废弃旧预览，重试仅重放原命令。 -->
  <footer class="role-actions">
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
        {{ issue === 'retry' ? t('retrySave') : label || t('confirm') }}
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
<style scoped src="../../access/access.css"></style>
<style scoped>
/* 焦点只用来带到开头，不画框。 */
.role-panel:focus {
  outline: none;
}

/* 办理按钮贴在底部，内容长时也够得着。侧栏内边距是 24，往下补齐才不露出后面的内容。 */
.role-actions {
  position: sticky;
  bottom: calc(-1 * var(--os-s5));
  z-index: 10;
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
  padding: var(--os-s3) 0;
  margin-top: var(--os-s4);
  background: var(--os-surface);
  border-top: var(--os-bw) solid var(--os-line);
}
</style>
