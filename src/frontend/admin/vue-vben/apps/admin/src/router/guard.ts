import type { RouteLocationNormalized, Router } from 'vue-router';

import { DEFAULT_HOME_PATH, LOGIN_PATH } from '@vben/constants';
import { preferences } from '@vben/preferences';
import { useAccessStore, useUserStore } from '@vben/stores';
import { findMenuByPath, startProgress, stopProgress } from '@vben/utils';

import { deskPage, leafPages, navAreas } from '#/layouts/shell/nav';
import { accessRoutes, coreRouteNames } from '#/router/routes';
import { useAuthStore } from '#/stores';
import {
  AGENT_LOGIN_PATH,
  holdVisit,
  visitWaiting,
} from '#/stores/agent/visit';
import { isFeishuPhone } from '#/stores/feishu/phone';
import { enterPending } from '#/stores/linked-case';

import { generateAccess } from './access';
import { entryTarget, selfPages } from './access-policy';
import { bookRoute } from './book-route';
import { loginPages } from './login-pages';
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
 * 飞书手机里的首页取底栏第一个入口：经理是今日，普通员工是我的入职或我的资料。
 * 没有人事待办的人（例如只管平台的人）和还要先选账套的人，仍去服务器给的首页。
 */
function landPhone() {
  const user = useUserStore();
  const info = user.userInfo;
  if (!isFeishuPhone() || !info || info.homePath === '/app/books') return;
  const pages = leafPages(useAccessStore().accessMenus);
  const homePath = navAreas(pages.map((page) => page.path))[0]?.pages[0];
  if (homePath && homePath !== deskPage)
    user.setUserInfo({ ...info, homePath });
}

/** 打开短码允许页。地址里带了内容时先取走短码，再换成干净的地址。 */
function enterAgent(to: RouteLocationNormalized) {
  if (to.name !== 'AgentLogin') return;
  if (to.fullPath !== AGENT_LOGIN_PATH) {
    holdVisit(to.query.code);
    return { path: AGENT_LOGIN_PATH, replace: true };
  }
  // 还没登录时也要记住，登录后不论用哪种方式都回到这一页。
  if (!useAccessStore().accessToken && !visitWaiting()) holdVisit('');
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

    // 短码不能带进登录页的地址，要在其他判断之前处理。
    const agent = enterAgent(to);
    if (agent) return agent;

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
      // 先按原来的规则核对能不能进，能进才取走待办网址里的编号。
      return migrate(to.path) ?? enterPending(to) ?? true;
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
    landPhone();

    // 从短码网址来的，登录后先回到允许页。短码由页面取走，只回来一次。
    if (visitWaiting()) return { path: AGENT_LOGIN_PATH, replace: true };

    // 专号不会取得成员资料，不沿用登录前收藏的管理页面。
    if (userStore.userInfo === null) {
      // AI 工具和修改密码只核对登录身份，专号也能打开。
      if (loginPages.includes(to.path)) return { path: to.path, replace: true };
      const granted = selfPages.filter((path) =>
        findMenuByPath(accessibleMenus, path),
      );
      return { path: entryTarget(to.path, granted), replace: true };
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
