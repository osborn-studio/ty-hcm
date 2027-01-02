<script setup lang="ts">
// 账套名称一直看得见，只有一个时不给切换。确认前不导航，没填完的表单保持原样。
import { computed, ref } from 'vue';

import { useI18n } from '@vben/locales';
import { useAccessStore } from '@vben/stores';

import { Alert, Button, Modal, Radio } from 'ant-design-vue';

import { $t } from '#/locales';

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
    <div v-if="current" class="book-now">
      <span class="book-label">{{ $t('osShell.book.label') }}</span>
      <button
        v-if="canSwitch"
        data-testid="book-switcher"
        :title="t('changeRange')"
        type="button"
        @click="choose"
      >
        <b>{{ current.name }}</b>
        <span class="book-change">{{ t('switch') }}</span>
      </button>
      <b v-else data-testid="book-name">{{ current.name }}</b>
    </div>
    <div v-else-if="session.issue" class="book-now">
      <span class="book-label">{{ $t('osShell.book.label') }}</span>
      <Button size="small" @click="session.load()">{{ t('refresh') }}</Button>
    </div>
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
<style scoped>
.book-now {
  display: flex;
  gap: var(--os-s2);
  align-items: center;
  min-width: 0;
  max-width: 260px;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);

  /* 手机上独占查找框下面的一行。 */
  @media (width <= 760px) {
    order: 9;
    width: calc(100% + 2 * var(--os-s4));
    max-width: none;
    min-height: var(--os-ctl);
    padding: 0 var(--os-s4);
    margin: 0 calc(-1 * var(--os-s4));
    background: var(--os-sunken);
    border-top: var(--os-bw) solid var(--os-line);
  }
}

.book-label {
  flex: none;

  /* 平板宽度放不下说明字，只给读屏读。 */
  @media (width >= 761px) and (width <= 1180px) {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
}

.book-now b {
  overflow: hidden;
  font-weight: var(--os-w-medium);
  color: var(--os-ink);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.book-now button[data-testid] {
  display: flex;
  gap: var(--os-s2);
  align-items: center;
  min-width: 0;
  height: var(--os-ctl);
  border-radius: var(--os-r-sm);

  @media (width <= 760px) {
    flex: 1;
    justify-content: space-between;
  }
}

.book-change {
  flex: none;
  text-decoration: underline;
  text-underline-offset: 3px;
}
</style>
