<script setup lang="ts">
// 换人、继续和终止均二次确认。终止需同时记录核实事实及依据。
import type { Ticket } from '../../../personnel/approval/desk';
import type { Action, Pool } from './actions';
import type { Decision } from './workflow';

import { computed, reactive, ref } from 'vue';

import { notification } from 'ant-design-vue';

import { personnelFailure, personnelMessage, usePersonnel } from '#/api';
import OsNotice from '#/components/os/os-notice.vue';

import { PersonnelReason } from '../../../personnel/shared';
import { actionLabel, allowed, consequence, reasonFor } from './actions';
import { blockedText as b } from './labels';
import { reviewKind } from './reviews';
import { outcome, PreviewFailure, resolution } from './workflow';

const props = defineProps<{
  disabled: boolean; // 翻页期间暂停办理
  names?: string; // 此页可见的审批人
  pool?: Pool; // 合格人查询结果
  ticket: Ticket; // 处置时的最新授权
}>();
const emit = defineEmits<{
  close: []; // 放弃办理
  conflict: []; // 版本已变化
  done: []; // 返回列表重读
  locked: [value: boolean]; // 在途保护
}>();
const { approval } = usePersonnel();
const review = computed(() => reviewKind(props.ticket));
const reason = ref<InstanceType<typeof PersonnelReason>>(); // 独立核对只要求原因
const busy = ref(false); // 提交锁
const unknown = ref(false); // 原号待核
const dialog = ref(false); // 二次确认
const action = ref<Action>('RESTORE'); // 当前确认的动作
const draft = reactive({ reason: '', evidence: '', reassignment: '' }); // 关闭抽屉前保留
const message = ref(''); // 已翻译的办理失败说明
const options = computed(() => allowed(props.ticket, props.pool));
const send = computed(() => resolution(approval, props.ticket, props.pool));
const ending = computed(() => isEnding(action.value));
const explanation = computed(() =>
  b(`effect.${consequence(props.ticket, action.value)}`),
);
// 重新打开的单据没有本人本次操作号，只能按详情授权刷新工作台。
const checking = computed(() => props.ticket.actions?.includes('CHECK'));
let last: Decision; // 仅在本次抽屉中回查

// 区分审批退回和已批准的办理终止。
function isEnding(value: Action) {
  return value === 'EXCEPTION_RETURN' || value === 'TERMINATE';
}

// 确认前检查换人原因，关闭弹窗不会清空用户草稿。
function confirm(value: Action) {
  if (
    busy.value ||
    unknown.value ||
    props.disabled ||
    !options.value.includes(value)
  )
    return;
  if (value === 'REASSIGN' && !reasonFor(value, draft.reassignment)) {
    notification.warning({ message: b('whyRequired') });
    return;
  }
  action.value = value;
  message.value = '';
  if (review.value) reason.value?.open();
  else dialog.value = true;
}

// 已受理不代表正式生效，特别区分恢复后仍然受阻。
function finish(result: string) {
  dialog.value = false;
  unknown.value = false;
  if (result === 'stillBlocked') {
    notification.warning({ message: b(result), description: b('retryLater') });
  } else {
    const description = result === 'terminated' ? explanation.value : undefined;
    notification.success({
      message: b(result),
      description,
      duration: description ? 10 : 4,
    });
  }
  emit('done');
}

// 失败保留表单和再次核对机会，409 必须先回到工作台取最新内容。
function failed(cause: unknown) {
  if (cause instanceof PreviewFailure) {
    message.value = b('previewFailed');
    return;
  }
  const code = personnelFailure(cause);
  if (code === 409) {
    dialog.value = false;
    unknown.value = false;
    emit('conflict');
  } else if (unknown.value || code === 503 || code === 'network') {
    dialog.value = false;
    unknown.value = true;
    message.value = b('state.checking');
  } else {
    message.value = personnelMessage(cause);
  }
}

// 提交和回查使用同一个命令实例，不允许在结果未明时更换动作。
async function submit() {
  if (busy.value || props.disabled) return;
  if (!unknown.value && !prepare()) return;
  busy.value = true;
  emit('locked', true);
  try {
    const result = await send.value(last);
    finish(outcome(last.action, result));
  } catch (error) {
    failed(error);
    // 明确的核对保存失败交回原因弹窗，保留原错误和重试提示。
    if (review.value && !unknown.value && message.value) return error;
  } finally {
    busy.value = false;
    emit('locked', unknown.value);
  }
}

// 不夹带切换按钮前的输入，依据与原因分别必填。
function prepare() {
  if (!options.value.includes(action.value)) return false;
  last = { action: action.value };
  if (action.value === 'REASSIGN') last.reason = draft.reassignment.trim();
  if (review.value) last.reason = draft.reason;
  if (!ending.value) return true;
  const { reason, evidence } = draft;
  if (!reasonFor(last.action, reason, evidence)) {
    message.value = b('proofRequired');
    return false;
  }
  last = { ...last, reason: reason.trim(), evidence: evidence.trim() };
  return true;
}

// 仅明确失败时保留核对原因弹窗，未知结果转为原号查询。
async function saveReview(value: string) {
  draft.reason = value;
  message.value = '';
  const error = await submit();
  if (error) throw error;
}
</script>

<template>
  <a-form v-if="options.includes('REASSIGN') && !unknown" :model="draft">
    <a-form-item name="reassignment" required :label="b('why')">
      <a-textarea
        v-model:value="draft.reassignment"
        :maxlength="500"
        :rows="3"
        :disabled="busy"
      />
    </a-form-item>
  </a-form>
  <slot></slot>
  <!-- 固定办理栏在长记录下保持可达。 -->
  <footer class="decision-bar">
    <template v-if="unknown">
      <span role="status">{{ message }}</span>
      <a-button :loading="busy" @click="submit">{{ b('lookup') }}</a-button>
    </template>
    <template v-else>
      <span v-if="options.includes('REASSIGN')" class="decision-hint">
        {{ b('noEnd') }}
      </span>
      <a-button :disabled="busy" @click="emit('close')">
        {{ b('close') }}
      </a-button>
      <a-button v-if="checking" @click="emit('done')">
        {{ b('lookup') }}
      </a-button>
      <a-button
        v-for="value in options"
        :key="value"
        :disabled="disabled || busy"
        :danger="isEnding(value)"
        :type="isEnding(value) ? 'default' : 'primary'"
        @click="confirm(value)"
      >
        {{ b(`action.${actionLabel(ticket, value)}`) }}
      </a-button>
    </template>
  </footer>
  <!-- 两个必填项适用于终止，换人只确认本步名单和原因。 -->
  <PersonnelReason
    v-if="review"
    ref="reason"
    :title="b(`action.${options[0] || action}`)"
    :consequence="b(`effect.${options[0] || action}`)"
    :save="saveReview"
  />
  <a-modal
    v-else
    v-model:open="dialog"
    :title="b(`confirm.${actionLabel(ticket, action)}`)"
    :mask-closable="false"
    :closable="!busy"
    :keyboard="!busy"
    :confirm-loading="busy"
    :cancel-button-props="{ disabled: busy }"
    :ok-button-props="{ danger: ending }"
    :ok-text="
      action === 'REASSIGN'
        ? b('ok')
        : b(`action.${actionLabel(ticket, action)}`)
    "
    :cancel-text="b('cancel')"
    @ok="submit"
  >
    <p v-if="ticket.blockedReason" class="break-words">
      {{ ticket.blockedReason }}
    </p>
    <p v-if="action === 'REASSIGN' && names">{{ names }}</p>
    <a-form v-if="ending" :model="draft" layout="vertical">
      <a-form-item name="reason" required :label="b('reason')">
        <a-textarea
          v-model:value="draft.reason"
          :maxlength="240"
          :rows="3"
          :disabled="busy"
        />
      </a-form-item>
      <a-form-item name="evidence" required :label="b('proof')">
        <a-textarea
          v-model:value="draft.evidence"
          :maxlength="259"
          :rows="3"
          :disabled="busy"
        />
      </a-form-item>
    </a-form>
    <p>{{ explanation }}</p>
    <OsNotice v-if="message" kind="bad">{{ message }}</OsNotice>
  </a-modal>
</template>
<style scoped>
.decision-bar {
  position: sticky;
  bottom: 0;
  z-index: 1;
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  align-items: center;
  justify-content: flex-end;
  padding: var(--os-s3) 0;
  background: var(--os-surface);
  border-top: var(--os-bw) solid var(--os-line);
}

.decision-hint {
  margin-right: auto;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}
</style>
