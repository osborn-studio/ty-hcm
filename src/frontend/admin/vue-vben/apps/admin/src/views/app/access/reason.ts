// 原因边界与 Go strings.TrimSpace 一致，NEL 属于空白，BOM 属于正文。
import { nextTick } from 'vue';

// 仅直授提交去边值。整单只借此比较原文，不改写输入。
export function trimReason(value: string) {
  return value.replaceAll(/^\p{White_Space}+|\p{White_Space}+$/gu, '');
}

// 等待错误提示渲染后将焦点移回本层输入，避免滚动到背景表单。
export async function focusReason(label?: HTMLElement) {
  await nextTick();
  const field = label?.querySelector('textarea');
  if (!field?.isConnected) return;
  field.focus({ preventScroll: true });
  field.scrollIntoView?.({ block: 'center' });
}

// 避免已收起的下拉把同一个 Esc 继续传给抽屉。捕获阶段仅观察。
const popupKeys = new WeakSet<KeyboardEvent>();
export function rememberPopup(event: KeyboardEvent) {
  const target = event.target;
  if (
    event.key === 'Escape' &&
    target instanceof Element &&
    target.matches('[role=combobox][aria-expanded=true]')
  )
    popupKeys.add(event);
}

// 保持候选的原有处理，阻止事件继续关闭 Vben 外层。
export function retainPopup(event: KeyboardEvent) {
  if (!popupKeys.has(event)) return false;
  event.preventDefault();
  event.stopPropagation();
  return true;
}

// 只在本层首尾环回，其余控件遵循浏览器原有顺序。
function drawerKey(event: KeyboardEvent) {
  if (retainPopup(event)) return;
  const panel = event.currentTarget;
  if (
    event.key !== 'Tab' ||
    !(panel instanceof HTMLElement) ||
    event.defaultPrevented
  )
    return;
  const active = document.activeElement;
  if (active?.closest('dialog[open]')) return;
  const list = controls(panel);
  // 在边界按 Tab 不能把焦点送到遮罩外。
  const first = list[0];
  const last = list.at(-1);
  if (!first || !last || active !== (event.shiftKey ? first : last)) return;
  event.preventDefault();
  (event.shiftKey ? last : first).focus();
}

// 只考虑当前可见、可聚焦且未锁定的控件。
function controls(panel: HTMLElement) {
  return [
    ...panel.querySelectorAll<HTMLElement>(
      'a[href],button,input,textarea,select,summary,[tabindex]',
    ),
  ].filter(
    (el) =>
      el.tabIndex >= 0 &&
      !el.matches(':disabled') &&
      !el.closest('[inert]') &&
      el.getClientRects().length > 0 &&
      getComputedStyle(el).visibility !== 'hidden',
  );
}

// 本地指令只作用于成员与权限详情两个 Ant 抽屉，包含标题栏关闭按钮。
export const vGrantLayer = {
  mounted(el: HTMLElement) {
    const panel = el.closest<HTMLElement>('.ant-drawer-content');
    if (!panel) return;
    panel.setAttribute('role', 'dialog');
    panel.setAttribute('aria-modal', 'true');
    panel.addEventListener('keydown', rememberPopup, true);
    panel.addEventListener('keydown', drawerKey);
  },
  beforeUnmount(el: HTMLElement) {
    const panel = el.closest<HTMLElement>('.ant-drawer-content');
    panel?.removeEventListener('keydown', rememberPopup, true);
    panel?.removeEventListener('keydown', drawerKey);
  },
};
