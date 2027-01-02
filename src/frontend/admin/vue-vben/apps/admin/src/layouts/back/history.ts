// 每打开一层多记一条地址相同的历史，返回键和侧滑就只退掉这一条，由这里关掉那一层。
import type { Router, RouterHistory } from 'vue-router';

import { closeLayer, countLayers, watchLayers } from './layers';

const mark = 'osLayer'; // 记在历史里：这一条下面开着几层
const look = 30; // 等这一轮页面变化结束再数
const decide = 80; // 关闭动画开始或提醒框出来要的时间
const limit = 1000; // 浏览器没有回应时最多等这么久

let active: () => boolean = () => false; // 是否在飞书手机里
let address: () => { href: string; path: string } | undefined; // 路由现在的地址
let folded: (() => void) | undefined; // 正在收回多余的记录，走到后调用
let settled = Promise.resolve(); // 收回完成
let leaving = false; // 已经交给路由换页，还没有结果
let restoring = false; // 路由没让离开，正在走回原来那一条
let timer: ReturnType<typeof setTimeout> | undefined;

/** 当前这一条记着几层。 */
const depth = () => Number(window.history.state?.[mark] ?? 0);
/** 应该有几层。换成电脑宽度后按没有处理。 */
const wanted = () => (active() ? countLayers() : 0);

/** 稍等一下再核对层数，连续的变化只算最后一次。 */
function later(wait = look) {
  clearTimeout(timer);
  timer = setTimeout(sync, wait);
}

/** 补上或收回记录，让历史和开着的层数一致。 */
function sync() {
  // 切到后台时页面被整个遮住，换页没有结果时地址还会变，都先不动。
  if (document.hidden || folded || leaving || !window.history.state) return;
  const want = wanted();
  for (let level = depth() + 1; level <= want; level++) add(level);
  if (depth() > want) fold(depth() - want);
}

/** 多记一条，地址不变。位置接着往后数，路由才知道隔了几条。 */
function add(level: number) {
  const state = window.history.state;
  window.history.pushState(
    { ...state, [mark]: level, position: Number(state.position ?? 0) + 1 },
    '',
  );
}

/** 用关闭按钮关掉的，把多出来的记录退回去，返回时不用多按。 */
function fold(steps: number) {
  settled = new Promise((resolve) => {
    const late = setTimeout(() => folded?.(), limit);
    folded = () => {
      clearTimeout(late);
      folded = undefined;
      resolve();
    };
  });
  window.history.go(-steps);
}

/** 弹层开着时页面可能换过地址，退回来以后补成现在的。 */
function align() {
  const now = address?.();
  const state = window.history.state;
  if (!now || !state || state.current === now.path) return;
  window.history.replaceState({ ...state, current: now.path }, '', now.href);
}

/** 先于路由收到返回。返回真表示已经处理，不再交给路由。 */
function handle() {
  if (restoring) return (restoring = false);
  const extra = depth() - wanted();
  if (folded) folded();
  else if (extra > 0) {
    // 从弹层里去了别的页面，它留下的那一条直接跳过。
    window.history.go(-extra);
    return true;
  } else if (extra < 0 && !leaving) closeLayer();
  else if (depth() === 0) {
    leaving = true;
    return false;
  }
  align();
  later(decide);
  return true;
}

/** 在路由之前接管返回。路由没让离开时会自己走回去，这一步要放行。 */
export function layeredHistory(create: () => RouterHistory): RouterHistory {
  const take = (event: PopStateEvent) => {
    if (active() && handle()) event.stopImmediatePropagation();
  };
  window.addEventListener('popstate', take);
  const history = create();
  // 其余能力照用原来的，只多看一眼路由自己走的那一步。
  return Object.assign(Object.create(history) as RouterHistory, {
    destroy() {
      window.removeEventListener('popstate', take);
      history.destroy();
    },
    go(delta: number, trigger?: boolean) {
      restoring = trigger === false;
      history.go(delta, trigger);
    },
  });
}

/** 路由建好后开始看着弹层。返回停止方法。 */
export function bindBack(router: Router, when: () => boolean) {
  active = when;
  address = () => {
    const path = router.currentRoute.value.fullPath;
    return { href: router.resolve(path).href, path };
  };
  // 刷新前开着的层已经没有了，这一条当成普通记录。
  const state = window.history.state;
  if (depth() > 0) window.history.replaceState({ ...state, [mark]: 0 }, '');
  const stops = [
    watchLayers(() => active() && later()),
    router.beforeResolve(() => settled),
    // 换页有了结果，重新数一遍开着几层。
    router.afterEach(() => {
      leaving = false;
      later();
    }),
    router.onError(() => {
      leaving = false;
    }),
  ];
  return () => {
    clearTimeout(timer);
    for (const stop of stops) stop();
    active = () => false;
  };
}
