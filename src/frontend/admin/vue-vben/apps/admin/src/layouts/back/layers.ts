// 现在开着哪几层：页面里的详情和表单，以及盖在上面的弹窗、侧栏和提醒框。
import {
  getCurrentInstance,
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  ref,
  watchEffect,
} from 'vue';

/** 页面里的一层。 */
interface PageLayer {
  close: () => void; // 与页面自己的返回相同，有没保存的内容会先提醒
}

// 组件库的侧栏没有弹窗标记。放大到满屏的照片自己写上标记。
const boxes =
  '[role="dialog"], [role="alertdialog"], .ant-drawer, [data-back-layer]';
const crosses = '.ant-modal-close, .ant-drawer-close, .lucide-x'; // 各种弹层的关闭按钮或它的图标
const pages: PageLayer[] = []; // 后打开的在后面
let boxed: HTMLElement[] = []; // 开着的弹层，按打开的先后排
let changed: () => void = () => {}; // 层数变了要通知谁

/** 页面里的详情或表单打开时登记，返回键就会先关它。 */
export function useBackLayer(shown: () => boolean, close: () => void) {
  const layer = { close };
  const active = ref(true); // 切到别的页签时不算
  const remove = () => {
    const index = pages.indexOf(layer);
    if (index !== -1) pages.splice(index, 1);
    changed();
  };
  watchEffect(() => {
    if (!active.value || !shown()) return remove();
    if (!pages.includes(layer)) pages.push(layer);
    changed();
  });
  if (!getCurrentInstance()) return;
  onActivated(() => (active.value = true));
  onDeactivated(() => (active.value = false));
  onBeforeUnmount(remove);
}

/** 弹层关掉后可能还留在页面上，按各组件库自己的标记判断。 */
function open(box: HTMLElement) {
  if (box.matches('.ant-drawer')) return box.matches('.ant-drawer-open');
  if (box.dataset.state === 'closed') return false;
  if (box.querySelector(':scope > .ant-modal[class*="-leave"]')) return false;
  return box.style.display !== 'none';
}

/** 重新看一遍开着的弹层，已经开着的保持原来的先后。 */
function look() {
  const found = [...document.querySelectorAll<HTMLElement>(boxes)].filter(
    (box) => open(box),
  );
  const kept = boxed.filter((box) => found.includes(box));
  boxed = [...kept, ...found.filter((box) => !kept.includes(box))];
  return boxed;
}

/** 一共开着几层。 */
export function countLayers() {
  return look().length + pages.length;
}

/** 关掉最上面一层。提醒框没有关闭按钮，按键盘的退出键处理。 */
export function closeLayer() {
  const box = look().at(-1);
  if (!box) return pages.at(-1)?.close();
  const cross = box.matches('[role="alertdialog"]')
    ? undefined
    : box.querySelector(crosses)?.closest('button');
  if (cross) return cross.click();
  // 组件库只认键码，框架只认键名，两个都写上。
  const init = { bubbles: true, cancelable: true, key: 'Escape', keyCode: 27 };
  box.dispatchEvent(new KeyboardEvent('keydown', init));
}

/** 弹层的开关不经过页面代码，看页面内容的变化。返回停止方法。 */
export function watchLayers(notify: () => void) {
  changed = notify;
  const observer = new MutationObserver(notify);
  observer.observe(document.body, {
    attributeFilter: ['class', 'data-back-layer', 'data-state', 'style'],
    childList: true,
    subtree: true,
  });
  return () => {
    changed = () => {};
    boxed = [];
    observer.disconnect();
  };
}
