// 同源仅广播失效标记。重新进入由路由守卫从服务器核验身份和菜单。
import { useAccessStore, useTabbarStore } from '@vben/stores';

import { listBooks } from '#/api/composables/books';
import { router } from '#/router';
import { releaseBookRequests } from '#/transport/rest';

import { available } from '../store/book-selection';
import { depart } from './book-departure';
import { bookEpoch } from './book-epoch';
import { holdAuto } from './feishu/auto-login';

let signOut: () => Promise<unknown>;
let leaving = false; // 离开旧文档后不解除遮蔽
let reloading = false; // 已为另一窗口的新会话重载，迟到的退出不再重载
let unverified = false; // 候选与已选菜单矛盾：保持受限直至主动刷新、退出或其他窗口完成选择
let suspended = false; // 离开或被缓存时不因计时器恢复
let restoreTicket = 0; // 新一轮恢复使迟到的核验失效
let pendingPage: (() => void) | undefined;
let checking = false; // 等待后台恢复复核
let panel: HTMLDivElement | undefined; // 业务不可见时提供手动刷新

// 仅活动账套页处理待选恢复，和聚焦共用同一套候选票据。
export function bindPendingPage(refresh: (() => void) | undefined) {
  pendingPage = refresh;
}

// 隐藏所有弹层并阻止键盘操作，保留可恢复的草稿。
export function shield() {
  document.body.inert = true;
  document.body.style.visibility = 'hidden';
  // 子元素可显式设为可见，只隐藏父节点不能防止页签穿透。
  document.body.style.setProperty('display', 'none', 'important');
  if (!panel) panel = createPanel();
  if (bookEpoch.conflict() && !panel.querySelector('[role="alert"]'))
    showConflict(panel, () => bookEpoch.exitConflict(signOut, clearAccess));
}

// 候选与已选菜单矛盾而服务未撤回原选择：不清菜单、不整页重入，只可刷新或退出。
export function restrictContradiction() {
  unverified = true;
  shield();
  releaseBookRequests();
  if (panel && !panel.querySelector('[role="alert"]'))
    showConflict(panel, exitUnverified);
}

function createPanel() {
  const container = document.createElement('div');
  container.className =
    'bg-background text-foreground fixed inset-0 flex flex-col items-center justify-center gap-4';
  // 刷新入口必须位于已隐藏的业务树之外。
  const retry = document.createElement('button');
  retry.className = 'bg-primary text-primary-foreground rounded-md px-5 py-3';
  retry.textContent = document.documentElement.lang.startsWith('en')
    ? 'Verify account book · Reload'
    : '正在核实账套，点击刷新';
  retry.addEventListener('click', () => window.location.reload());
  container.append(retry);
  document.documentElement.append(container);
  return container;
}

// 启动阶段还没有挂载选账页，提示和两个操作必须始终在受限业务树之外。
function showConflict(
  container: HTMLDivElement,
  exitAction: () => Promise<void>,
) {
  const warning = document.createElement('p');
  warning.setAttribute('role', 'alert');
  warning.textContent = document.documentElement.lang.startsWith('en')
    ? 'Unable to verify your account book. Reload or sign out.'
    : '无法核实账套状态，请刷新或退出';
  container.prepend(warning);
  const exit = exitButton();
  exit.addEventListener('click', async () => {
    exit.disabled = true;
    await exitAction();
    if (reloading) return;
    // 新页面回来前计时器和跨窗口通知仍会触发，不能再重载或解除遮蔽。
    leaving = true;
    window.location.reload();
  });
  container.append(exit);
}

// 退出只针对本页当时的登录和选择；请求期间另一窗口已换会话时保留其状态。
// 退出请求遇 401 时认证仓库续期并轮换凭据代次，同一登录同一选择仍须清本地。
async function exitUnverified() {
  const seen = bookEpoch.capture();
  if (!seen || !bookEpoch.current(seen)) return;
  try {
    await signOut();
  } catch {
    console.error('[选账] 未能确认服务端退出');
  } finally {
    if (bookEpoch.release(seen)) clearAccess();
  }
}

// 认证仍存在而版本不可核实时只能刷新或明确退出，禁止生成新代次。
function restrict() {
  leaving = true;
  shield();
  releaseBookRequests();
  if (!panel?.querySelector('[role="alert"]')) {
    const exit = exitButton();
    exit.addEventListener('click', exitRestricted);
    panel?.append(exit);
  }
  return false;
}

function exitButton() {
  const exit = document.createElement('button');
  exit.className = 'text-primary rounded-md border px-5 py-2';
  exit.textContent = document.documentElement.lang.startsWith('en')
    ? 'Sign out'
    : '退出登录';
  // 主动退出后停在登录页，不自动再用飞书登录。
  exit.addEventListener('click', holdAuto);
  return exit;
}

// 本地访问一旦清空即处于离开途中：能力码消失不能让业务区重新挂载。
// 旧文档此后也不再解除遮蔽，否则重载完成前会露出已退出的人的业务内容。
function clearAccess() {
  leaving = true;
  depart();
  const access = useAccessStore();
  access.$reset();
  access.$persist();
}

// 未发现新登录时只退出当前本地会话。
function exitRestricted() {
  if (!bookEpoch.available()) clearAccess();
  window.location.reload();
}

// 只有有效的活动页可以移除遮蔽。
function reveal() {
  if (
    leaving ||
    unverified ||
    suspended ||
    checking ||
    document.hidden ||
    bookEpoch.capture()?.pending ||
    !bookEpoch.current()
  )
    return;
  // 重新确认当前选择之后再恢复布局。
  panel?.remove();
  panel = undefined;
  document.body.inert = false;
  document.body.style.removeProperty('display');
  document.body.style.visibility = '';
}

// 切换后完整销毁旧文档，旧标签不能重写其他页刚持久化的新会话。
export function leaveBook(path = '/app/workbench') {
  leaving = true;
  reloading = true;
  shield();
  releaseBookRequests();
  window.history.replaceState(null, '', router.resolve(path).href);
  window.location.reload();
}

// 每次读取最新版本，通知内容不能作为授权来源。
function inspect() {
  if (leaving) return;
  const state = bookEpoch.changed();
  if (state === 'lost' && !bookEpoch.available()) {
    return restrict();
  }
  if (state === 'selection' || state === 'lost') return leaveBook();
  if (state === 'pending') return shield();
  // 仅凭据轮换时重读持久化状态。
  if (state === 'refresh') {
    useAccessStore().$hydrate();
    bookEpoch.sync();
  }
  if (panel) reveal();
}

// 恢复活动时先验证原账是否仍有权，异常时保留遮蔽和重新加载入口。
// 候选矛盾时处于受限状态，只由主动刷新重新核验，页签恢复不轮询也不重入。
async function restore() {
  if (document.hidden || leaving || unverified) return;
  const ticket = ++restoreTicket;
  suspended = false;
  checking = true;
  inspect();
  const access = useAccessStore();
  if (leaving || bookEpoch.capture()?.pending || !bookEpoch.current()) {
    checking = false;
    return;
  }
  // 只有服务仍确认原选择时才允许恢复。
  try {
    const enabled = access.accessCodes.includes('hcm:books:enabled');
    const selected = bookEpoch.capture()?.book;
    if (enabled && !selected && pendingPage) {
      // load 同步清空旧候选。只展示受限页，读取失败也可刷新或退出。
      pendingPage();
      await Promise.resolve();
    } else if (enabled) {
      const list = await listBooks();
      if (ticket !== restoreTicket || !bookEpoch.current()) return;
      if (!matches(list, selected, false)) return leaveBook();
    }
    if (ticket !== restoreTicket) return;
    checking = false;
    reveal();
  } catch {
    if (ticket !== restoreTicket) return;
    if (!bookEpoch.capture()?.book) bookEpoch.history().interrupt();
    shield();
  }
}

// 并排窗口漏通知时仅比较本地标记，不向服务端轮询。
export async function watchBook(logout: () => Promise<unknown>) {
  signOut = logout;
  const access = useAccessStore();
  if (access.accessToken && !bookEpoch.capture()) return restrict();
  if (bookEpoch.capture()?.pending) {
    shield();
    await bookEpoch.recover(checkOriginal).catch(() => shield());
    if (leaving) return false;
    if (!bookEpoch.current()) {
      inspect();
      return false;
    }
    // 路由初始化前重置旧账页签。
  }
  resetOldTabs();
  bindListeners();
  inspect();
  return !leaving;
}

// 页签由各窗口独立持久化。重开旧标签时也要在路由初始化前清掉旧账记录。
function resetOldTabs() {
  const choice = bookEpoch.capture()?.choice;
  const key = `${bookEpoch.key}-tabs`;
  if (choice && sessionStorage.getItem(key) === choice) return;
  const tabs = useTabbarStore();
  tabs.$reset();
  tabs.$persist();
  if (choice) sessionStorage.setItem(key, choice);
  else sessionStorage.removeItem(key);
}

// 页面恢复时先核实版本，非活动页保持遮蔽。
function bindListeners() {
  window.addEventListener('storage', inspect);
  window.addEventListener('pagehide', () => {
    suspended = true;
    shield();
  });
  window.addEventListener('pageshow', (event) => {
    if (event.persisted) void restore();
    // 文档重新可见时先核实授权。
  });
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) shield();
    else void restore();
  });
  window.setInterval(() => {
    if (!document.hidden) inspect();
  }, 150);
}

// 失败后必须核实原选择仍有效，或由服务明确撤回。不能沿用旧业务页进入新账。
export async function checkOriginal() {
  const list = await listBooks();
  if (!bookEpoch.current() || !bookEpoch.capture()?.pending) return;
  if (list.mustReselect === true && !list.selectedId) {
    bookEpoch.retire();
    leaveBook('/app/books');
    return;
  }
  const original = bookEpoch.capture()?.book;
  if (matches(list, original, true)) {
    bookEpoch.resume();
    reveal();
  } else {
    bookEpoch.block();
    shield();
  }
}

// 页面恢复只接受服务端仍认可的选择，空集或矛盾响应不能恢复原业务。
function matches(
  list: Awaited<ReturnType<typeof listBooks>>,
  original: string | undefined,
  rejected: boolean,
) {
  const ids = available(list.items).map((item) => item.id ?? '');
  const selected = list.selectedId ?? '';
  const decision = bookEpoch
    .history()
    .decide(ids, selected, Boolean(list.mustReselect), rejected);
  if (decision === 'conflict' || list.mustReselect) return false;
  return original ? selected === original : !selected || decision === 'active';
}
