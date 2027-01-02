// 飞书回来的两个固定地址。页面用的是带 # 的地址，飞书回调不能带 #，所以单独处理。
// 本文件不引用其他模块：要在页面程序加载之前，先把登录码从地址里拿掉。
export const FEISHU_PATH = '/auth/feishu'; // 站内处理页
const ENTRY = '/feishu/entry'; // 在飞书里打开
const CALLBACK = '/feishu/callback'; // 浏览器授权回来

// 在飞书里打开。
export interface EntryLanding {
  auto: boolean; // 是否系统自动发起
  kind: 'entry';
  target?: string; // 登录后要回到的页面
}

// 浏览器授权回来。
export interface CallbackLanding {
  code: string; // 一次性登录码
  denied: boolean; // 本人点了拒绝，或飞书没有放行
  kind: 'callback';
  state: string; // 一次性校验值
}

let landing: CallbackLanding | EntryLanding | undefined; // 只在内存里等待处理

/** 取出回调参数。飞书只在拒绝时带 error。 */
function readCallback(search: string): CallbackLanding {
  const query = new URLSearchParams(search);
  return {
    code: query.get('code') ?? '',
    denied: query.has('error'),
    kind: 'callback',
    state: query.get('state') ?? '',
  };
}

/** 启动时最先调用。取出参数后马上换掉地址，不新增历史记录。 */
export function captureLanding() {
  const path = window.location.pathname.replace(/\/$/, '');
  // 其他地址不处理，原样交给路由。
  if (path !== ENTRY && path !== CALLBACK) return;
  landing =
    path === CALLBACK
      ? readCallback(window.location.search)
      : { auto: false, kind: 'entry' };
  window.history.replaceState(null, '', `/#${FEISHU_PATH}`);
}

/** 登录页在飞书里转到处理页时，带上要回到的页面。 */
export function offerEntry(entry: Omit<EntryLanding, 'kind'>) {
  landing = { ...entry, kind: 'entry' };
}

/** 取出待处理的内容，只能取一次。 */
export function takeLanding() {
  const current = landing;
  landing = undefined;
  return current;
}
