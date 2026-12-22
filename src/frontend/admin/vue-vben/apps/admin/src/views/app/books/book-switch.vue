<script setup lang="ts">
// 顶部选择不会在确认前导航，底层页面与未完成的表单保持原样。
import { computed, ref } from 'vue';

import { useI18n } from '@vben/locales';
import { useAccessStore } from '@vben/stores';

import { Alert, Button, Modal, Radio } from 'ant-design-vue';

import { bookSummary, showSwitch } from './book-summary';
import { bookMessages } from './messages';
import { useBooks } from './use-books';

const { t, locale } = useI18n({ messages: bookMessages, useScope: 'local' });
const { enabled, session } = useBooks();
const access = useAccessStore();
const open = ref(false);
const pending = ref('');
const current = computed(() =>
  session.items.find((item) => item.id === session.state.bookId),
);
const target = computed(() =>
  session.items.find((item) => item.id === pending.value),
);
const canSwitch = computed(() =>
  showSwitch(current.value, session.items.length),
);

// 每次打开都回读可选范围，权限发生变化时不复用旧选项。
async function choose() {
  pending.value = '';
  open.value = true;
  await session.load();
}

// 只把当前仍然获权的不同候选送到原切换事务。
async function confirm() {
  const id = target.value?.id;
  if (!id || id === current.value?.id || !canSwitch.value || session.busy)
    return;
  await session.select(id);
}
</script>
<template>
  <template
    v-if="enabled && !access.accessCodes.includes('hcm:books:required')"
  >
    <Button
      v-if="canSwitch"
      data-testid="book-switcher"
      type="text"
      :title="t('changeRange')"
      @click="choose"
    >
      <span class="max-w-48 truncate">{{ current?.name }}</span>
      <span class="text-primary ml-2 text-xs">{{ t('switch') }}</span>
    </Button>
    <Button v-else-if="session.issue" type="link" @click="session.load()">
      {{ t('refresh') }}
    </Button>
    <Modal
      :open="open"
      :title="t('changeRange')"
      :closable="!session.busy"
      :mask-closable="!session.busy"
      :keyboard="!session.busy"
      @cancel="open = false"
    >
      <p class="text-muted-foreground my-3">{{ t('explain') }}</p>
      <Radio.Group v-model:value="pending" class="w-full">
        <div v-for="item in session.items" :key="item.id" class="border-b py-3">
          <Radio
            :value="item.id"
            :disabled="item.id === current?.id || session.busy"
            :data-testid="`switch-to-${item.id}`"
          >
            <span class="break-words font-medium">{{ item.name }}</span>
            <span
              v-if="item.id === current?.id"
              class="text-muted-foreground ml-2 text-xs"
            >
              {{ t('current') }}
            </span>
            <span class="text-muted-foreground mt-1 block break-words text-xs">
              {{ bookSummary(item, locale) }}
            </span>
          </Radio>
        </div>
      </Radio.Group>
      <Alert
        v-if="session.issue"
        type="error"
        show-icon
        class="mt-4"
        :message="t(session.issue)"
      />
      <Alert
        v-else-if="target"
        type="warning"
        show-icon
        class="mt-4"
        :message="t('switchWarning', { name: target.name })"
      />
      <template #footer>
        <Button
          data-testid="switch-cancel"
          :disabled="session.busy"
          @click="open = false"
        >
          {{ t('cancel') }}
        </Button>
        <Button v-if="session.issue" type="primary" @click="choose">
          {{ t('refresh') }}
        </Button>
        <Button
          v-else
          type="primary"
          data-testid="switch-confirm"
          :loading="session.busy"
          :disabled="!target || !canSwitch"
          @click="confirm"
        >
          {{ t('confirmSwitch') }}
        </Button>
      </template>
    </Modal>
  </template>
</template>
