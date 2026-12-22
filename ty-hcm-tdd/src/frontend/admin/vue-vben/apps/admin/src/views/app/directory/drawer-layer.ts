// 三处业务抽屉共用草稿比较、活动层判定与键盘焦点约束。
import type { Ref } from 'vue';
import { nextTick, watch } from 'vue';

export interface CloseState {
  /** 办理中。 */
  busy: boolean;
  /** 候选已展开。 */
  candidate: boolean;
  /** 待确认是否放弃。 */
  confirming: boolean;
  /** 本地改动。 */
  dirty: boolean;
}

// 对完整快照做结构化比较，显式零值与布尔值均属于草稿内容。
export function draftChanged(original: unknown, current: unknown) {
  return JSON.stringify(original) !== JSON.stringify(current);
}

// 候选、确认框、抽屉依次退出，提交期间不接受任何关闭动作。
export function closeDecision(state: CloseState) {
  if (state.busy) return 'blocked' as const;
  if (state.candidate) return 'candidate' as const;
  if (state.confirming) return 'continue' as const;
  return state.dirty ? ('confirm' as const) : ('close' as const);
}

// 排除隐藏祖先、禁用表单和视觉上不可用的控件。
function available(element: HTMLElement) {
  if (
    element.matches(':disabled') ||
    element.closest(
      '[hidden],[inert],[aria-hidden="true"],[aria-disabled="true"]',
    )
  )
    return false;
  // 逐级判断 display，子元素计算样式不会继承父级的 none。
  for (
    let node: HTMLElement | null = element;
    node;
    node = node.parentElement
  ) {
    const css = getComputedStyle(node);
    if (css.display === 'none' || css.visibility === 'hidden') return false;
  }
  return true;
}

// 只循环本抽屉及其关闭按钮，跳过负 tabindex 的程序化焦点。
function focusable(root: HTMLElement) {
  const selector =
    'button,input:not([type="hidden"]),select,textarea,a[href],summary,[tabindex]';
  return [...root.querySelectorAll<HTMLElement>(selector)].filter(
    (element) =>
      (element.tabIndex >= 0 ||
        (!element.hasAttribute('tabindex') &&
          element.matches('button,input,select,textarea,a[href],summary'))) &&
      available(element),
  );
}

// 抽屉打开后聚焦首个可操作控件。
export function focusFirst(root: HTMLElement) {
  focusable(root)[0]?.focus();
}

// 候选展开时消费第一次 Esc，收起候选并回焦其选择器。
export function closeCandidate(
  event: KeyboardEvent,
  open: boolean,
  setOpen: (value: false) => void,
  control?: HTMLElement | null,
) {
  if (event.key !== 'Escape' || !open) return false;
  event.preventDefault();
  event.stopPropagation();
  setOpen(false);
  control?.focus();
  return true;
}

// Tab 到达边界时循环到当前层另一端，中间顺序仍由浏览器维护。
export function trapFocus(event: KeyboardEvent, root: HTMLElement) {
  const items = focusable(root);
  if (items.length === 0) return;
  const active = document.activeElement;
  const first = items[0];
  const last = items.at(-1);
  if (!first || !last) return;
  if (
    (!event.shiftKey && active === last) ||
    (event.shiftKey && active === first)
  ) {
    event.preventDefault();
    (event.shiftKey ? last : first).focus();
  }
}

// 原触发入口失权消失时，回焦当前获权区域的可编程标题。
export function restoreFocus(
  target?: HTMLElement | null,
  fallback?: HTMLElement | null,
) {
  const next = target?.isConnected && available(target) ? target : fallback;
  next?.focus();
}

// Ant 的弹层挂在 body，活动选项由 combobox 的 aria-activedescendant 管理。
function candidateIn(root: HTMLElement) {
  return root.querySelector<HTMLElement>(
    '[role="combobox"][aria-expanded="true"]',
  );
}

// 方向键仍交给选择器，Tab 和 Esc 只作用于当前活动层。
function drawerKey(
  event: KeyboardEvent,
  root: HTMLElement,
  confirming: boolean,
  close: () => void,
) {
  if (confirming) return;
  const candidate = candidateIn(root);
  if (event.key === 'Tab' && candidate) {
    event.preventDefault();
    candidate.focus();
    return;
  }
  if (event.key === 'Tab') trapFocus(event, root);
  if (event.key === 'Escape' && !candidate) {
    event.preventDefault();
    event.stopPropagation();
    close();
  }
}

// 在真实 Sheet 或 Ant 内容层监听，不依赖组件是否转发事件。
export function useDrawerKeys(
  body: Ref<HTMLElement | undefined>,
  confirming: Ref<boolean>,
  close: () => void,
) {
  watch(
    body,
    (panel, _, cleanup) => {
      if (!panel) return;
      const root =
        panel.closest<HTMLElement>('.ant-drawer-content,[role="dialog"]') ??
        panel;
      // 监听真实容器，销毁后立即解绑。
      const keydown = (event: KeyboardEvent) =>
        drawerKey(event, root, confirming.value, close);
      root.addEventListener('keydown', keydown, true);
      cleanup(() => root.removeEventListener('keydown', keydown, true));
      void nextTick(() => focusFirst(panel));
    },
    { flush: 'post' },
  );
}
