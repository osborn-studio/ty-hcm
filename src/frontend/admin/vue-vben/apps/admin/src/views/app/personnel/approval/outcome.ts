// 独立核对与审批的共用提交状态，失败不展示业务原文。
import { ref, type Ref } from 'vue';

import { notification } from 'ant-design-vue';

import { personnelFailure, personnelMessage } from '#/api';

import { approvalConflict } from './conflict';
import { t } from './labels';

// 与 Vue 的多事件签名逐项匹配。
type Events = ((event: 'conflict', message?: string) => void) &
  ((event: 'done') => void) &
  ((event: 'locked', value: boolean) => void);

// 未查清前拒绝其他写操作。
function failure(
  error: unknown,
  context: { kind?: string; modal: boolean },
  unknown: Ref<boolean>,
  emit: Events,
) {
  const code = personnelFailure(error);
  if (code === 409 && !unknown.value) {
    const message = approvalConflict(error, context.kind);
    if (message) emit('conflict', message);
    else emit('conflict');
  } else if (code === 503 || code === 'network' || unknown.value)
    unknown.value = true;
  else report(error, context.modal);
}

// 提交期间不允许连点或退出。
function runner(
  emit: Events,
  busy: Ref<boolean>,
  unknown: Ref<boolean>,
  kind?: string,
) {
  return async (send: () => Promise<unknown>, modal = false) => {
    if (busy.value) return;
    busy.value = true;
    emit('locked', true);
    try {
      await send();
      unknown.value = false;
      notification.success({ message: t('success') });
      emit('done');
    } catch (error) {
      failure(error, { modal, kind }, unknown, emit);
    } finally {
      busy.value = false;
      emit('locked', unknown.value);
    }
  };
}

// 独立持有每一份任务的办理状态。
export function useOutcome(emit: Events, kind?: string) {
  const busy = ref(false);
  const unknown = ref(false);
  return { busy, unknown, run: runner(emit, busy, unknown, kind) };
}

// 原因框保存失败须回到填写状态。
function report(error: unknown, modal: boolean) {
  if (modal) throw error;
  const message = personnelMessage(error);
  if (message) notification.error({ message });
}
