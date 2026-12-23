// 切换后按新会话重建个人信息、权限与动态路由，不执行会使新会话失效的退出接口。
import type { TokenReply } from '#/api/generated/hcm/hcm/service/v1';

import { resetAllStores, useAccessStore } from '@vben/stores';

import { selectBook } from '#/api/composables/books';
import { queryClient } from '#/plugins/vue-query';
import { resetRoutes, router } from '#/router';
import { releaseBookRequests } from '#/transport/rest';

import { depart } from './book-departure';
import { bookEpoch } from './book-epoch';
import { checkOriginal, leaveBook, shield } from './book-monitor';
import { bookTransition } from './book-session';

// 页面统一从本模块取整页级选账动作；候选矛盾时保持受限而不是重选。
export { restrictContradiction } from './book-monitor';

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
// 清码到整页重载之间业务区不得重新挂载，也不因能力码清空再触发候选读取。
export function reselectBook() {
  depart();
  releaseBookRequests();
  queryClient.clear();
  const access = useAccessStore();
  access.setAccessCodes([]);
  access.setAccessMenus([]);
  access.setIsAccessChecked(false);
  enterWorkspace('/app/books');
}

// 使用 Pinia 已有的会话持久化策略，敏感令牌不放入地址或页面参数。
function adoptBookSession(reply: TokenReply, book: string) {
  const access = useAccessStore();
  bookTransition(reply, {
    clear: clearSelection,
    install(state) {
      access.$patch(state);
      access.$persist();
      bookEpoch.finish(book);
    },
    reload: leaveBook,
  });
}

// 选择请求与回执持久化共用同一登录锁，切换前不删除原草稿。
export function switchBook(book: string) {
  return bookEpoch.run(async () => {
    bookEpoch.begin();
    shield();
    releaseBookRequests();
    try {
      const reply = await selectBook(book); // 先核实当前选择再采纳
      if (!bookEpoch.current()) throw new Error('选择已失效');
      adoptBookSession(reply, book);
      return reply;
    } catch (error) {
      if (bookEpoch.current()) await checkOriginal();
      // 已撤权的旧视图不能用拒选回调再发起候选查询。
      if (!bookEpoch.current())
        throw new DOMException('Book selection changed', 'AbortError');
      throw error;
    }
  });
}
