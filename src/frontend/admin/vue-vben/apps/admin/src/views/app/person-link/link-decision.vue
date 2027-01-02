<script setup lang="ts">
// 通过、退回和撤回的确认页。三种都先看完整内容，再点确认。
import type { PersonLink } from '#/api/composables/person-links';

import { computed, ref, watch } from 'vue';

import { useI18n } from '@vben/locales';

import { Button, Checkbox, Input } from 'ant-design-vue';

import { OsNotice } from '#/components/os';

import { reasonText, showAlert } from './form';
import LinkFacts from './link-facts.vue';
import { messages } from './messages';

/** 三种办理。 */
export type Decision = 'approve' | 'return' | 'withdraw';

const props = defineProps<{
  busy: boolean; // 正在提交
  issue: string; // 上次提交的结果
  kind: Decision; // 办哪一种
  row: PersonLink; // 正在看的申请
}>();
const emit = defineEmits<{
  back: []; // 返回清单
  submit: [input: { accepted: boolean; reason: string }]; // 提交或按原请求重试
}>();
const { t } = useI18n({ messages, useScope: 'local' });
const accepted = ref(false);
const reason = ref('');
const problem = ref('');
const root = ref<HTMLElement>();
// 补了内容，旧的提示马上收起，点确认时再重新核对。
watch([accepted, reason], () => {
  problem.value = '';
});

// 核对期间姓名变了，也要补出勾选。
const asking = computed(
  () =>
    props.kind === 'approve' &&
    (!!props.row.nameDiffers || props.issue === 'reason.PERSON_LINK_NAME'),
);
// 勾过或写过都算有内容，离开前由抽屉先问。
defineExpose({
  dirty: computed(() => accepted.value || !!reason.value.trim()),
});

// 缺少确认或原因时说明，留在本页。
function confirm() {
  const text = reasonText(reason.value) ?? '';
  problem.value = '';
  if (asking.value && !accepted.value) problem.value = 'acceptIssue';
  if (props.kind === 'return' && !text) problem.value = 'reasonIssue';
  if (problem.value) return void showAlert(root.value);
  emit('submit', { accepted: accepted.value, reason: text });
}

// 没有办成的说明也要看得到。
watch(
  () => props.issue,
  (issue) => issue && showAlert(root.value),
);

// 没有收到结果时只能按原请求重试。
const unknown = computed(() => props.issue === 'retry');
const labels = {
  approve: 'confirmApprove',
  return: 'confirmReturn',
  withdraw: 'confirmWithdraw',
};
</script>
<template>
  <section
    ref="root"
    class="access-block link-decision"
    data-testid="link-decision"
  >
    <h3>{{ t(kind) }}</h3>
    <OsNotice :kind="kind === 'approve' ? 'warn' : 'note'">
      {{ t(`${kind}Note`) }}
    </OsNotice>
    <div class="access-box"><LinkFacts :row="row" /></div>
    <!-- 姓名不同必须明确确认。 -->
    <Checkbox
      v-if="asking"
      v-model:checked="accepted"
      class="link-accept"
      data-testid="link-accept"
      :disabled="busy || unknown"
    >
      {{ t('accept') }}
    </Checkbox>
    <!-- 退回原因提交人会看到。 -->
    <label v-if="kind === 'return'" class="access-field">
      <span>{{ t('returnReason') }}</span>
      <Input.TextArea
        v-model:value="reason"
        data-testid="link-return-reason"
        :disabled="busy || unknown"
        :rows="3"
      />
    </label>
    <!-- 缺少内容的说明和提交结果都放在按钮上方。 -->
    <OsNotice v-if="problem" data-testid="link-problem" kind="bad" role="alert">
      {{ t(problem) }}
    </OsNotice>
    <slot></slot>
    <!-- 等待重试时不能返回，免得换成另一种办理。 -->
    <footer class="access-actions">
      <Button
        data-testid="link-back"
        :disabled="busy || unknown"
        @click="emit('back')"
      >
        {{ t('back') }}
      </Button>
      <!-- 没有收到结果时，按钮改成按原申请重试。 -->
      <Button
        data-testid="link-confirm"
        :loading="busy"
        type="primary"
        @click="confirm"
      >
        {{ t(unknown ? 'retryButton' : labels[kind]) }}
      </Button>
    </footer>
  </section>
</template>
<style scoped src="../access/access.css"></style>
<style scoped>
.link-decision {
  display: grid;
  gap: var(--os-s3);
}

.link-decision > h3,
.link-decision > footer {
  margin: 0;
}

/* 整块都能点，手机上也好按。 */
.link-accept {
  display: flex;
  align-items: center;
  min-height: var(--os-ctl);
  padding: var(--os-s2) var(--os-s3);
  margin: 0;
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);
}
</style>
