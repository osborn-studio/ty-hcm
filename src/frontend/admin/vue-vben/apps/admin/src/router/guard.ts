import type { Router } from 'vue-router';

import { DEFAULT_HOME_PATH, LOGIN_PATH } from '@vben/constants';
import { preferences } from '@vben/preferences';
import { useAccessStore, useUserStore } from '@vben/stores';
import { findMenuByPath, startProgress, stopProgress } from '@vben/utils';

import { accessRoutes, coreRouteNames } from '#/router/routes';
import { useAuthStore } from '#/stores';

import { generateAccess } from './access';
import { bookRoute } from './book-route';
import { workspaceRedirect } from './workspace-redirect';

// 新菜单建立后才能迁移收藏地址；没有对应动作时不展示旧目录。
function migrate(path: string) {
  const access = useAccessStore();
  // 清理旧版收藏地址之前先尊重后端给出的待选账套入口。
  const pending = bookRoute(
    path,
    access.accessCodes,
    useUserStore().userInfo?.homePath,
  );
  if (pending) return { path: pending, replace: true };
  const paths = [
    '/app/opm/user/list',
    '/app/permission/role',
    '/app/workbench',
  ].filter((p) => findMenuByPath(access.accessMenus, p));
  // 失权的成员页从历史再次进入时回到仍获权的工作台。
  if (
    path === '/app/permission/role' &&
    access.accessCodes.includes('hcm:books:enabled') &&
    !paths.includes(path) &&
    paths.includes('/app/workbench')
  )
    return { path: '/app/workbench', replace: true };
  const target = workspaceRedirect(path, access.accessCodes, paths);
  if (target) return { path: target, replace: true };
}

/**
 * 通用守卫配置
 * @param router
 */
function setupCommonGuard(router: Router) {
  // 记录已经加载的页面
  const loadedPaths = new Set<string>();

  router.beforeEach((to) => {
    to.meta.loaded = loadedPaths.has(to.path);

    // 页面加载进度条
    if (!to.meta.loaded && preferences.transition.progress) {
      startProgress();
    }
    return true;
  });

  router.afterEach((to) => {
    // 记录页面是否加载,如果已经加载，后续的页面切换动画等效果不在重复执行

    loadedPaths.add(to.path);

    // 关闭页面加载进度条
    if (preferences.transition.progress) {
      stopProgress();
    }
  });
}

/**
 * 权限访问守卫配置
 * @param router
 */
function setupAccessGuard(router: Router) {
  router.beforeEach(async (to, from) => {
    const accessStore = useAccessStore();
    const userStore = useUserStore();
    const authStore = useAuthStore();

    // 基本路由，这些路由不需要进入权限拦截
    if (coreRouteNames.includes(to.name as string)) {
      if (to.path === LOGIN_PATH && accessStore.accessToken) {
        return decodeURIComponent(
          (to.query?.redirect as string) ||
            userStore.userInfo?.homePath ||
            DEFAULT_HOME_PATH,
        );
      }
      return true;
    }

    // accessToken 检查
    if (!accessStore.accessToken) {
      // 明确声明忽略权限访问权限，则可以访问
      if (to.meta.ignoreAccess) {
        return true;
      }

      // 没有访问权限，跳转登录页面
      if (to.fullPath !== LOGIN_PATH) {
        return {
          path: LOGIN_PATH,
          // 如不需要，直接删除 query
          query:
            to.fullPath === DEFAULT_HOME_PATH
              ? {}
              : { redirect: encodeURIComponent(to.fullPath) },
          // 携带当前跳转的页面，登录后重新跳转该页面
          replace: true,
        };
      }
      return to;
    }

    // 是否已经生成过动态路由
    if (accessStore.isAccessChecked) {
      return migrate(to.path) ?? true;
    }

    // 生成路由表
    // 当前登录用户的功能权限码

    const userPermissionCodes = await authStore.getUserPermissionCodes();
    if (!userPermissionCodes) {
      return false;
    }

    // 生成菜单和路由
    const { accessibleMenus, accessibleRoutes } = await generateAccess({
      roles: userPermissionCodes,
      router,
      // 则会在菜单中显示，但是访问会被重定向到403
      routes: accessRoutes,
    });

    // 保存菜单信息和路由信息
    accessStore.setAccessMenus(accessibleMenus);
    accessStore.setAccessRoutes(accessibleRoutes);
    accessStore.setIsAccessChecked(true);

    // 专号不会取得成员资料，不沿用登录前收藏的管理页面。
    if (userStore.userInfo === null) {
      return { path: '/app/my-entry', replace: true };
    }

    const redirectPath = (from.query.redirect ??
      (to.path === DEFAULT_HOME_PATH
        ? userStore.userInfo?.homePath || DEFAULT_HOME_PATH
        : to.fullPath)) as string;

    const destination = router.resolve(decodeURIComponent(redirectPath));
    return (
      migrate(destination.path) ?? {
        ...destination,
        replace: true,
      }
    );
  });
}

/**
 * 项目守卫配置
 * @param router
 */
function createRouterGuard(router: Router) {
  /** 通用 */
  setupCommonGuard(router);
  /** 权限访问 */
  setupAccessGuard(router);
}

export { createRouterGuard };
