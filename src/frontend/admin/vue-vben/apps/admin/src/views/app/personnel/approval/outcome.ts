// 独立核对与审批的共用提交状态，失败不展示业务原文。
import { ref } from 'vue';

import { notification } from 'ant-design-vue';

import { personnelFailure, personnelMessage } from '#/api';

import { t } from './labels';

// 与 Vue 的多事件签名逐项匹配。
type Events = ((event: 'conflict') => void) &
  ((event: 'done') => void) &
  ((event: 'locked', value: boolean) => void);

// 在途和结果未知时阻止再次办理。
export function useOutcome(emit: Events) {
  const busy = ref(false);
  const unknown = ref(false);
  // 弹窗自行处理已知失败，保留输入。
  async function run(send: () => Promise<unknown>, modal = false) {
    if (busy.value) return;
    busy.value = true;
    emit('locked', true);
    try {
      await send();
      unknown.value = false;
      notification.success({ message: t('success') });
      emit('done');
    } catch (error) {
      const code = personnelFailure(error);
      if (code === 409 && !unknown.value) emit('conflict');
      else if (code === 503 || code === 'network' || unknown.value)
        unknown.value = true;
      else report(error, modal);
    } finally {
      busy.value = false;
      emit('locked', unknown.value);
    }
  }
  return { busy, unknown, run };
}

// 原因框保存失败须回到填写状态。
function report(error: unknown, modal: boolean) {
  if (modal) throw error;
  const message = personnelMessage(error);
  if (message) notification.error({ message });
}
