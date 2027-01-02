// 手机输入法弹出时页面高度不变，量出它占多高，让底部按钮让到上面。
import { getCurrentScope, onScopeDispose, ref } from 'vue';

const SMALLEST = 120; // 地址栏收放在这个高度以内，不当成输入法

/** 输入法占住的高度，没有弹出时是 0。 */
export function useKeyboardInset() {
  const inset = ref(0);
  const view = window.visualViewport;
  // 双指放大也会让可见高度变小，这时不动。
  function measure() {
    if (!view) return;
    const hidden = window.innerHeight - view.height - view.offsetTop;
    const open = view.scale <= 1.01 && hidden > SMALLEST;
    inset.value = open ? Math.round(hidden) : 0;
  }
  measure();
  view?.addEventListener('resize', measure);
  // 离开页面后不再监听。
  if (getCurrentScope())
    onScopeDispose(() => view?.removeEventListener('resize', measure));
  return inset;
}
