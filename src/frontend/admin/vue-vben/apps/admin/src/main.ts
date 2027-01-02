import { initPreferences } from '@vben/preferences';
import { unmountGlobalLoading } from '@vben/utils';

import { overridesPreferences } from './preferences';
import { captureVisit } from './stores/agent/visit';
import { captureLanding } from './stores/feishu/landing';
import { savedMode } from './theme/saved-mode';

/**
 * 应用初始化完成之后再进行页面加载渲染
 */
async function initApplication() {
  // name用于指定项目唯一标识
  // 用于区分不同项目的偏好设置以及存储数据的key前缀以及其他一些需要隔离的数据
  const env = import.meta.env.PROD ? 'prod' : 'dev';
  const appVersion = import.meta.env.VITE_APP_VERSION;
  const namespace = `${import.meta.env.VITE_APP_NAMESPACE}-${appVersion}-${env}`;

  // app偏好设置初始化
  // 覆盖项总是优先于本机保存的内容，所以浅深色要先读出本人上次的选择再传入
  await initPreferences({
    namespace,
    overrides: {
      ...overridesPreferences,
      theme: { ...overridesPreferences.theme, mode: savedMode(namespace) },
    },
  });

  // 启动应用并挂载
  // vue应用主要逻辑及视图
  const { bootstrap } = await import('./bootstrap');
  await bootstrap(namespace);

  // 移除并销毁loading
  unmountGlobalLoading();
}

// 先把登录码从地址里取走，再加载路由和其他程序。
captureLanding();
// 命令行给的网址带着短码，同样先从地址里取走。
captureVisit();
initApplication();
