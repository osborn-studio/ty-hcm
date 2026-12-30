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
    <div v-if="explaining && actions.includes('DISPUTE')" class="space-y-4">
      <p>{{ $t('myEntry.proxyNote') }}</p>
      <p>{{ selected.map((key) => entryLabel(key)).join('、') }}</p>
      <label class="block">
        <span>{{ $t('myEntry.disputeReason') }}</span>
        <textarea
          v-model="reason"
          :disabled="busy"
          class="bg-background w-full rounded border p-2"
          rows="4"
          maxlength="500"
        ></textarea>
      </label>
      <div class="flex justify-end gap-2">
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
    <template v-else>
      <slot></slot>
      <EntryReview :data="data" :sources="sources" />
      <p>{{ $t('myEntry.proxyNote') }}</p>
      <div class="flex flex-wrap justify-end gap-2">
        <template v-if="actions.includes('DISPUTE')">
          <a-select
            v-model:value="selected"
            mode="multiple"
            class="min-w-52"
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
        <a-button
          v-if="actions.includes('CONFIRM')"
          type="primary"
          :loading="busy"
          @click="confirm"
        >
          {{ $t('myEntry.confirm') }}
        </a-button>
      </div>
    </template>
  </AModal>
</template>
