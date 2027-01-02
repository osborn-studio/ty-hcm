<script setup lang="ts">
import type { PhotoSource } from '../personnel/shared/photo-viewer';
// 代录核对与只读资料异议。只有明确可答复的动作才出现在窗口中。
import type { EntryData } from './shared/fields';

import { computed, ref } from 'vue';

import { $t } from '@vben/locales';

import { Modal as AModal } from 'ant-design-vue';

import EntryReview from './entry-review.vue';
import { entryFields, entryLabel, entryMaterials } from './shared';

const props = defineProps<{
  actions: string[]; // 可用动作
  answer: (fields?: string[], reason?: string) => boolean | Promise<boolean>; // 答复
  busy: boolean; // 正在提交
  data: EntryData; // 可核对资料
  sources?: Record<string, PhotoSource>; // 获准查看原件
}>();
const open = defineModel<boolean>('open', { required: true }); // 核对窗
const explaining = ref(false); // 当前正在补充异议
const reason = ref(''); // 只在本单保留失败后的输入
const selected = ref<string[]>([]); // 本次有误项
const options = computed(() => {
  const fields = entryFields(props.data).map((row) => row.key);
  const photos = entryMaterials(props.data)
    .filter((row) => row.present)
    .map((row) => row.key);
  return [...new Set([...fields, ...photos])].map((value) => ({
    value,
    label: entryLabel(value),
  }));
});

// 失败时保留原因，成功重读后由父组件同步关闭。
async function dispute() {
  const text = reason.value.trim();
  if (props.busy || !text || selected.value.length === 0) return;
  if (await props.answer(selected.value, text)) {
    explaining.value = false;
    reason.value = '';
    open.value = false;
  }
}

// 确认无误不附带已选择的异议项。
async function confirm() {
  if (await props.answer()) open.value = false;
}
</script>

<template>
  <AModal
    v-model:open="open"
    :title="
      $t(actions.includes('CONFIRM') ? 'myEntry.proxyTitle' : 'myEntry.recheck')
    "
    :width="940"
    :footer="null"
    :mask-closable="false"
  >
    <div v-if="explaining && actions.includes('DISPUTE')" class="entry-answer">
      <p>{{ $t('myEntry.proxyNote') }}</p>
      <strong>
        {{
          selected.map((key) => entryLabel(key)).join($t('myEntry.separator'))
        }}
      </strong>
      <!-- 哪里不对由本人写，最多 500 字。 -->
      <label class="entry-answer-reason">
        <span>{{ $t('myEntry.disputeReason') }}</span>
        <textarea
          v-model="reason"
          :disabled="busy"
          rows="4"
          maxlength="500"
        ></textarea>
      </label>
      <div class="entry-answer-actions">
        <a-button :disabled="busy" @click="explaining = false">
          {{ $t('myEntry.cancel') }}
        </a-button>
        <a-button
          type="primary"
          :loading="busy"
          :disabled="!reason.trim()"
          @click="dispute"
        >
          {{ $t('myEntry.disputeSubmit') }}
        </a-button>
      </div>
    </div>
    <!-- 先核对再答复，有误要先选出是哪几项。 -->
    <div v-else class="entry-answer">
      <slot></slot>
      <EntryReview :data="data" :sources="sources" />
      <p>{{ $t('myEntry.proxyNote') }}</p>
      <div class="entry-answer-actions">
        <template v-if="actions.includes('DISPUTE')">
          <a-select
            v-model:value="selected"
            :aria-label="$t('myEntry.disputeFields')"
            mode="multiple"
            class="entry-answer-pick"
            :placeholder="$t('myEntry.disputeFields')"
            :options="options"
          />
          <a-button
            :disabled="selected.length === 0 || busy"
            @click="explaining = true"
          >
            {{ $t('myEntry.dispute') }}
          </a-button>
        </template>
        <!-- 都对就确认，是这里的主要操作。 -->
        <a-button
          v-if="actions.includes('CONFIRM')"
          type="primary"
          :loading="busy"
          @click="confirm"
        >
          {{ $t('myEntry.confirm') }}
        </a-button>
      </div>
    </div>
  </AModal>
</template>

<style scoped>
.entry-answer {
  display: flex;
  flex-direction: column;
  gap: var(--os-s4);
}

.entry-answer p {
  margin: 0;
  color: var(--os-ink-2);
}

/* 输入框跟其他输入框一个样式，手机上字号 16。 */
.entry-answer-reason textarea {
  display: block;
  width: 100%;
  padding: var(--os-s2);
  margin-top: var(--os-s1);
  font-size: var(--os-t-md);
  color: var(--os-ink);
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-sm);
}

.entry-answer-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
}

.entry-answer-pick {
  min-width: 208px;
}

/* 手机上一行一个，按钮不挤在一起。 */
.entry-answer-actions > :deep(*) {
  @media (width <= 760px) {
    flex: 1 1 100%;
  }
}
</style>
