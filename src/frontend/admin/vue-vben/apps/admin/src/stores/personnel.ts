// 人事资料只存在本页内存，跨登录与选账失效信号也覆盖迟到响应。
import { getCurrentScope, onScopeDispose, watch } from 'vue';

let epoch = 0; // 仅作当前文档的请求代次
const cleaners = new Set<() => void>(); // 组件、弹层、查询清理回调

// 同步撤下旧内容，先推进代次再允许重新读取。
export function clearPersonnel() {
  epoch++;
  for (const clear of cleaners) clear();
}

// 非组件调用方可显式注销，组件卸载时自动回收。
export function onPersonnelClear(clear: () => void) {
  cleaners.add(clear);
  const stop = () => cleaners.delete(clear);
  if (getCurrentScope()) onScopeDispose(stop);
  return stop;
}

// 只观察平台已有的会话与菜单，不按角色重算权限。
export function observePersonnel(access: {
  accessCodes: string[]; // 当前权限码
  accessRoutes: unknown[]; // 当前菜单路由
  accessToken: null | string; // 登录状态
  isAccessChecked: boolean; // 授权是否仍有效
}) {
  return watch(
    [
      () => Boolean(access.accessToken),
      () => access.isAccessChecked,
      () => access.accessRoutes,
      () => access.accessCodes,
    ],
    clearPersonnel,
    { flush: 'sync' },
  );
}

// 成功和异常都核实代次，旧错误也不能撤销新页面。
export function personnelGuard() {
  const sent = epoch;
  return () => {
    if (sent !== epoch) throw new DOMException('人员资料已失效', 'AbortError');
  };
}

// 筛选受影响的页签，不关闭无关的工作台和角色管理页面。
export function isPersonnelTab(path: string) {
  return /^\/app\/(?:personnel|my-entry|my-profile|roles\/personnel-fields|today|workbench\/(?:pending|mine|handled))(?:\/|$)/.test(
    path,
  );
}
