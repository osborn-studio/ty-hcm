// 离开前先等待本人决定；关闭弹窗和保存失败都留在原页。
import type { Ref } from 'vue';
import { ref } from 'vue';

// 单次离开询问，可由取消和失败处理共同结束。
function promptLeave(open: Ref<boolean>) {
  let finish: ((allow: boolean) => void) | undefined;
  function wait() {
    open.value = true;
    return new Promise<boolean>((resolve) => {
      finish = resolve;
    });
  }
  function settle(allow: boolean) {
    finish?.(allow);
    finish = undefined;
    open.value = false;
  }
  return { wait, settle };
}

// 已经保存过的资料无需再次询问。
export function leaveDecision(
  dirty: Ref<boolean>,
  save: () => boolean | Promise<boolean>,
) {
  const open = ref(false); // 仅一份离开请求
  const prompt = promptLeave(open);
  function ask() {
    if (!dirty.value) return true;
    if (open.value) return false;
    return prompt.wait();
  }
  // 点击保存后，等待服务端明确回执再离开。
  async function choose(action: 'cancel' | 'discard' | 'save') {
    const allow = action === 'save' ? await save() : action === 'discard';
    prompt.settle(allow);
  }
  return { open, ask, choose };
}
