// 切换后按新会话重建个人信息、权限与动态路由，不执行会使新会话失效的退出接口。
import type { TokenReply } from '#/api/generated/hcm/hcm/service/v1';

import { resetAllStores, useAccessStore } from '@vben/stores';

import { queryClient } from '#/plugins/vue-query';
import { resetRoutes, router } from '#/router';
import { releaseBookRequests } from '#/transport/rest';

import { bookTransition } from './book-session';

// 失效旧查询和计时器，清除角色、菜单、页签缓存与原有登录人。
function clearSelection() {
  releaseBookRequests();
  queryClient.clear();
  resetRoutes();
  resetAllStores();
}

// 整页重入销毁 KeepAlive 草稿、应用订阅和旧页的浏览器上下文。
function enterWorkspace(path = '/app/workbench') {
  const target = router.resolve(path).href;
  window.history.replaceState(null, '', target);
  window.location.reload();
}

// 原选择被撤回时保留本人登录，丢弃旧业务缓存，按新菜单重新选账。
export function reselectBook() {
  releaseBookRequests();
  queryClient.clear();
  const access = useAccessStore();
  access.setAccessCodes([]);
  access.setAccessMenus([]);
  access.setIsAccessChecked(false);
  enterWorkspace('/app/books');
}

// 使用 Pinia 已有的会话持久化策略，敏感令牌不放入地址或页面参数。
export function adoptBookSession(reply: TokenReply) {
  const access = useAccessStore();
  bookTransition(reply, {
    clear: clearSelection,
    install(state) {
      access.$patch(state);
      access.$persist();
    },
    reload: enterWorkspace,
  });
}
