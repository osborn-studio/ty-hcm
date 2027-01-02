// 弹层开着时键盘只在弹层里走。框架的弹窗和侧栏不管这件事，组件库的自己会管。

const stops = 'a[href], button, input, select, textarea, [tabindex="0"]'; // 键盘能停的地方

// 看不见和不可用的停不住，往下找第一个真能停的。
function settleOn(panel: HTMLElement, back: boolean) {
  const found = [...panel.querySelectorAll<HTMLElement>(stops)];
  if (back) found.reverse();
  for (const item of found) {
    item.focus();
    if (document.activeElement === item) return;
  }
  panel.focus();
}

/** 返回登记新弹层和停止的方法。 */
export function keepFocus() {
  const panels: HTMLElement[] = []; // 开着的弹层，后开的在后
  let step = ''; // 刚按的是 Tab 时记下方向

  // 关掉的弹层已经不在页面上。
  const top = () => panels.findLast((panel) => panel.isConnected);
  const onKey = (event: KeyboardEvent) => {
    step = event.key === 'Tab' ? (event.shiftKey ? 'back' : 'next') : '';
  };
  const onPointer = () => {
    step = '';
  };

  // 只拦键盘走到后面页面的情况，下拉和日历挂在外面，不受影响。
  const onFocus = (event: FocusEvent) => {
    const panel = top();
    if (!step || !panel || !(event.target instanceof Element)) return;
    if (event.target.closest('.shell')) settleOn(panel, step === 'back');
  };

  /** 弹层自己没有放焦点时，放到弹层上，读屏先读标题。 */
  function enter(panel: Element) {
    if (!(panel instanceof HTMLElement) || !panel.hasAttribute('tabindex'))
      return;
    panels.push(panel);
    setTimeout(() => {
      if (top() !== panel || panel.contains(document.activeElement)) return;
      panel.focus({ preventScroll: true });
    });
  }

  document.addEventListener('keydown', onKey, true);
  document.addEventListener('pointerdown', onPointer, true);
  document.addEventListener('focusin', onFocus);
  return {
    enter,
    stop() {
      document.removeEventListener('keydown', onKey, true);
      document.removeEventListener('pointerdown', onPointer, true);
      document.removeEventListener('focusin', onFocus);
    },
  };
}
