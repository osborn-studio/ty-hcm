// 填了内容还没提交时，关闭、返回和重新读取都先问一次。
import { nextTick, shallowRef } from 'vue';

import { restoreFocus } from './drawer-layer';

/** 离开前的确认。changed 返回真时先问，同意放弃后才执行原来的动作。 */
export function useLeave(changed: () => boolean) {
  const leaving = shallowRef<() => void>();
  let trigger: HTMLElement | null = null;

  // 已经在问时不再接受别的离开动作。
  function leave(next: () => void) {
    if (leaving.value) return;
    if (!changed()) return next();
    trigger = document.activeElement as HTMLElement | null;
    leaving.value = next;
  }

  // 继续编辑，焦点回到刚才的按钮。
  function stay() {
    leaving.value = undefined;
    void nextTick(() => restoreFocus(trigger));
  }

  // 放弃已填内容，办刚才要办的事。
  function discard() {
    const next = leaving.value;
    leaving.value = undefined;
    next?.();
  }
  return { discard, leave, leaving, stay };
}
