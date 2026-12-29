// 业务路由初始化后，绑定一次平台级失权回收。
import { watch } from 'vue';

import { useAccessStore, useTabbarStore, useUserStore } from '@vben/stores';

import { queryClient } from '#/plugins/vue-query';
import { forgetRoster } from '#/views/app/personnel/roster-context';

import {
  clearPersonnel,
  isPersonnelTab,
  observePersonnel,
  onPersonnelClear,
} from './personnel';

let bound = false; // 当前应用只绑定一组平台监听

// 已有账套切换会清空全局缓存，局部撤权只清理人事模块。
function clearWorkspace() {
  forgetRoster();
  queryClient.removeQueries({ queryKey: ['personnel'] });
  const tabs = useTabbarStore();
  tabs.tabs = tabs.tabs.filter((tab) => !isPersonnelTab(tab.path));
  void tabs.updateCacheTabs();
}

// 保留续期中的正常请求，换人登录由平台的人员标识识别。
export function bindPersonnelSession() {
  if (bound) return;
  bound = true;
  const user = useUserStore();
  observePersonnel(useAccessStore());
  watch(() => user.userInfo?.id, clearPersonnel, { flush: 'sync' });
  onPersonnelClear(clearWorkspace);
}
