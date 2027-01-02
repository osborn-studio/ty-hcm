// 操作提示：全页只有一条，后来的替换先前的。停 10 秒，看的时候不消失。
import { readonly, ref } from 'vue';

/** 提示停留的时长。 */
const STAY = 10_000;

/** 一条提示。 */
export interface OsToast {
  /** 提示文字，写清对谁做了什么。 */
  text: string;
  /** 撤回的办法。做不到撤回就不传，不显示按钮。 */
  undo?: () => void;
}

const current = ref<OsToast>();
let timer: ReturnType<typeof setTimeout> | undefined;

/** 重新计时。 */
function start() {
  clearTimeout(timer);
  timer = setTimeout(closeToast, STAY);
}

/** 显示一条提示。 */
export function showToast(text: string, options: Omit<OsToast, 'text'> = {}) {
  current.value = { text, ...options };
  start();
}

/** 收起提示。 */
export function closeToast() {
  clearTimeout(timer);
  current.value = undefined;
}

/** 提示条组件用：当前内容，以及停在上面时暂停计时。 */
export function useToast() {
  return {
    hold: () => clearTimeout(timer),
    release: start,
    toast: readonly(current),
  };
}
