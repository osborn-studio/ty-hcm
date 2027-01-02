import { defineOverridesPreferences } from '@vben/preferences';

/**
 * @description 项目配置文件
 * 只需要覆盖项目中的一部分配置，不需要的配置不用覆盖，会自动使用默认配置
 * !!! 更改配置后请清空缓存，否则可能不生效
 */
export const overridesPreferences = defineOverridesPreferences({
  app: {
    name: import.meta.env.VITE_APP_TITLE,
    accessMode: 'backend',
    enableCheckUpdates: false,
    defaultAvatar: '/hcm.svg',
    // 外框由自己的顶栏和底栏提供，框架的版式设置不再开放。
    enablePreferences: false,
  },
  header: { enable: false },
  sidebar: { enable: false },
  tabbar: { enable: false },
  breadcrumb: { enable: false },
  logo: { source: '/hcm.svg' },
  copyright: { enable: false },
  // 换页不盖遮罩，由页面自己画轮廓。顶部进度条保留。
  transition: { loading: false },
  widget: { notification: false, lockScreen: false },
});
