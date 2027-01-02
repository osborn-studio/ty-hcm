import { createApp, watchEffect } from 'vue';

import { registerAccessDirective } from '@vben/access';
import { preferences } from '@vben/preferences';
import { initStores, useAccessStore } from '@vben/stores';
import '@vben/styles';
import '@vben/styles/antd';

import { useTitle } from '@vueuse/core';

import { logout } from '#/api/composables/auth';
import { bindBack } from '#/layouts/back';
import { pageName } from '#/layouts/shell/use-shell';
import { setupI18n } from '#/locales';
import { setupVueQuery } from '#/plugins/vue-query';
import { RequestClient } from '#/transport/rest';

import { initComponentAdapter } from './adapter/component';
import { initFormAdapter } from './adapter/form';
import App from './app.vue';
import { registerGlobComp } from './registerGlobComp';
import { router } from './router';
import { useAuthStore } from './stores';
import { watchBook } from './stores/book-monitor';
import { barTitle, isFeishuPhone } from './stores/feishu/phone';

import '#/theme/tokens.css';
import '#/theme/bridge.css';
import '#/theme/controls.css';
import '#/theme/lists.css';

async function bootstrap(namespace: string) {
  // 初始化组件适配器
  await initComponentAdapter();
  initFormAdapter();

  const app = createApp(App);

  // 注册全局组件
  registerGlobComp(app);

  // 初始化 Vue Query
  setupVueQuery(app);

  // 国际化 i18n 配置
  await setupI18n(app);

  // 配置 pinia-store
  await initStores(app, { namespace });

  // 注入 RequestClient 回调（业务层 → 基础设施层）
  // 必须在 initStores 之后，因为 getToken 依赖 accessStore
  const accessStore = useAccessStore();
  const authStore = useAuthStore();
  RequestClient.init(import.meta.env.VITE_GLOB_API_URL, {
    getToken: () => accessStore.accessToken,
    refreshToken: () => authStore.refreshToken(),
    onReAuthenticate: () => authStore.reauthenticate(),
    onError: () => console.error('[RequestClient] REQUEST_FAILED'),
  });

  if (!(await watchBook(logout))) return;

  // 安装权限指令
  registerAccessDirective(app);

  // 配置路由及路由守卫
  app.use(router);

  // 飞书手机里，返回键先关掉打开着的那一层
  bindBack(router, isFeishuPhone);

  // 动态更新标题
  watchEffect(() => {
    if (preferences.app.dynamicTitle) {
      const { meta, path } = router.currentRoute.value;
      const name = meta?.title ? pageName({ name: meta.title, path }) : '';
      // 飞书标题栏直接显示网页标题，那里只写页面名称。
      if (isFeishuPhone()) barTitle.value = name || preferences.app.name;
      useTitle(
        barTitle.value || (name ? `${name} - ` : '') + preferences.app.name,
      );
    }
  });

  app.mount('#app');
}

export { bootstrap };
