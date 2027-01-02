// 弹窗和抽屉共用：里面的候选或日历展开时，第一次 Esc 只收这一层。
import { useEventListener } from '@vueuse/core';

// 还在页面上的日历。收起动画播放期间已经算收起。
const CALENDAR = '.ant-picker-dropdown:not([class*="-leave"])';

// 日期框自己不标明是否展开，只能看日历还在不在。同一时间只会展开一个。
function calendarOpen() {
  return [...document.querySelectorAll<HTMLElement>(CALENDAR)].some(
    (item) => item.style.display !== 'none',
  );
}

// 焦点所在的选择器是否正展开候选，或者日期框是否正展开日历。
function expanded(event: KeyboardEvent) {
  const target = event.target;
  if (event.key !== 'Escape' || !(target instanceof Element)) return false;
  if (target.closest('[role="combobox"][aria-expanded="true"]')) return true;
  return !!target.closest('.ant-picker') && calendarOpen();
}

/**
 * 判断这次 Esc 是否已经由候选用掉。
 * 事件传到浮层时选择器已经收起，所以在按键到达选择器之前先记下来。
 */
export function useCandidateEscape() {
  // 最近一次由候选用掉的按键。
  let used: KeyboardEvent | undefined;
  useEventListener(
    'keydown',
    (event: KeyboardEvent) => {
      used = expanded(event) ? event : undefined;
    },
    { capture: true },
  );
  return (event: KeyboardEvent) => event === used;
}

// 候选用掉的这一次只传到弹窗内容为止，外面的弹窗收不到，就不会跟着关。
function hold(event: KeyboardEvent) {
  if (!expanded(event) || !(event.target instanceof Element)) return;
  // 只拦这一次。控件自己先拦下时，留着的监听下次按键就作废。
  const stop = (next: Event) => {
    if (next === event) next.stopPropagation();
  };
  event.target
    .closest('.ant-modal-content')
    ?.addEventListener('keydown', stop, { once: true });
}

/**
 * 组件库自带的弹窗自己监听 Esc，没有地方拦，启动时统一装一次。
 * 返回撤下的方法。
 */
export function holdCandidateEscape() {
  window.addEventListener('keydown', hold, { capture: true });
  return () => window.removeEventListener('keydown', hold, { capture: true });
}
