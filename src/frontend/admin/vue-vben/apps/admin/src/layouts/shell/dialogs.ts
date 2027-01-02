// 框架的弹窗和侧栏关掉后不把键盘焦点还回去，图标按钮也没有读屏名称。
// 在外框统一补上，各页面不用各写一遍，也不改框架源码。
import { keepFocus } from './keep-focus';

/** 图标按钮的读屏名称，跟着当前语言走。 */
export interface DialogNames {
  close: string;
  size: string;
}

const box = '[role="dialog"]'; // 框架和组件库的弹层都有这个标记
const icons = {
  close: '.lucide-x',
  size: '.lucide-expand, .lucide-shrink',
}; // 框架标题栏里只有图标的按钮

// 已经有名字的按钮保持原样。
function nameButtons(panel: Element, names: DialogNames) {
  for (const key of ['close', 'size'] as const)
    for (const icon of panel.querySelectorAll(icons[key])) {
      const button = icon.closest('button');
      if (button && !button.hasAttribute('aria-label') && !button.title)
        button.setAttribute('aria-label', names[key]);
    }
}

// 原来的按钮已经不在时，落到内容区，键盘不用从头走。
function giveBack(from?: HTMLElement) {
  const active = document.activeElement;
  if (active && active !== document.body) return;
  if (from?.isConnected) return from.focus({ preventScroll: true });
  const main = document.querySelector<HTMLElement>('.shell-body main');
  main?.setAttribute('tabindex', '-1');
  main?.focus({ preventScroll: true });
}

/** 看着页面上的弹层，返回停止方法。 */
export function watchDialogs(names: () => DialogNames) {
  const keeper = keepFocus();
  const openers = new Map<Element, HTMLElement | undefined>(); // 每个弹层是从哪打开的
  let last: HTMLElement | undefined; // 最近一次的焦点

  // 焦点第一次进到弹层时，上一个焦点就是打开它的地方。
  const onFocus = (event: FocusEvent) => {
    if (!(event.target instanceof HTMLElement)) return;
    const panel = event.target.closest(box);
    if (panel && !openers.has(panel)) openers.set(panel, last);
    last = event.target;
  };

  // 弹层都挂在页面最外层，只看这一层的增减。
  const observer = new MutationObserver((records) => {
    for (const node of records.flatMap((record) => [...record.addedNodes])) {
      if (!(node instanceof Element)) continue;
      const panel = node.matches(box) ? node : node.querySelector(box);
      if (!panel) continue;
      nameButtons(panel, names());
      keeper.enter(panel);
    }
    // 后打开的先还，套着的弹层才能回到上一层。
    for (const [panel, from] of [...openers].reverse()) {
      if (panel.isConnected) continue;
      openers.delete(panel);
      giveBack(from);
    }
  });

  document.addEventListener('focusin', onFocus);
  observer.observe(document.body, { childList: true });
  return () => {
    document.removeEventListener('focusin', onFocus);
    keeper.stop();
    observer.disconnect();
  };
}
