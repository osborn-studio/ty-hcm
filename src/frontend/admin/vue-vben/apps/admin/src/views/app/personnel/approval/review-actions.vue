<script setup lang="ts">
// 独立核对公用提交区。办理结果未知时只允许回查。
import type { ResultEvents, Review } from './reviews';

import { ref } from 'vue';

import { $t } from '@vben/locales';

import { personnelCommand } from '#/api';

import { PersonnelReason } from '../shared';
import ActionBar from './action-bar.vue';
import { t } from './labels';
import { useOutcome } from './outcome';

const props = defineProps<{
  action: string; // 确认结论
  directReturn?: boolean; // 原工号退补无原因入参
  fingerprint?: string; // 非敏感确认项
  lookup: (input: Review) => Promise<boolean>; // 仅查询状态
  noReturn?: boolean; // 同名直接选择结论
  note?: string; // 核对说明
  ready: boolean; // 必看凭据齐备
  submit: (input: Review) => Promise<unknown>; // 当次核对
}>();
const emit = defineEmits<ResultEvents>();
const reason = ref<InstanceType<typeof PersonnelReason>>();
const { busy, unknown, run } = useOutcome(emit);
let last: Review; // 仅当前组件内使用
type Choice = { fingerprint?: string } & Omit<Review, 'requestId'>;

// 固定未知提交的原始操作，不能二次写入。
const commit = personnelCommand<Choice, boolean>(
  async (input) => {
    last = input;
    await props.submit(input);
    return true;
  },
  async () =>
    (await props.lookup(last)) ? { done: true, value: true } : { done: false },
);

// 二次确认后按当前核对结论执行。
async function send(action: string, note?: string) {
  if (!unknown.value && action !== 'RETURN' && !props.ready) return;
  await run(
    () => commit({ action, reason: note, fingerprint: props.fingerprint }),
    action === 'RETURN' && !props.directReturn && !unknown.value,
  );
}
</script>

<template>
  <!-- 必看和必填没有完成时，说明为什么还不能点确定。 -->
  <ActionBar
    :hint="
      ready || unknown
        ? undefined
        : $t('osEntry.approval.wait', { action: t('confirmDecision') })
    "
  >
    <template v-if="unknown">
      <span role="status">{{ t('unknown') }}</span>
      <a-button :loading="busy" @click="send(last.action)">
        {{ t('lookup') }}
      </a-button>
    </template>
    <template v-else>
      <a-popconfirm
        v-if="directReturn"
        :title="t('returnConfirm')"
        @confirm="send('RETURN')"
      >
        <a-button :disabled="busy">{{ t('RETURN') }}</a-button>
      </a-popconfirm>
      <a-button v-else-if="!noReturn" :disabled="busy" @click="reason?.open()">
        {{ t('RETURN') }}
      </a-button>
      <!-- 每次确认只针对当前人和已核实的一份资料。 -->
      <a-popconfirm
        :title="$t('osEntry.approval.sure', { action: t(action) })"
        :disabled="!ready || busy"
        @confirm="send(action, note)"
      >
        <a-button type="primary" :disabled="!ready" :loading="busy">
          {{ t('confirmDecision') }}
        </a-button>
      </a-popconfirm>
      <PersonnelReason
        v-if="!directReturn && !noReturn"
        ref="reason"
        :title="t('returnTitle')"
        :label="t('returnReason')"
        :consequence="t('reviewImpact')"
        :save="(value) => send('RETURN', value)"
      />
    </template>
  </ActionBar>
</template>
