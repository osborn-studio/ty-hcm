// 后端授权成功后才将业务页面加入 Vben。
import type {
  ComponentRecordType,
  GenerateMenuAndRoutesOptions,
} from '@vben/types';

import { generateAccessible } from '@vben/access';

import { fetchNavigation } from '#/api';
import { BasicLayout } from '#/layouts';
import { bindPersonnelSession } from '#/stores/personnel-session';
import { presentBooksRoute } from '#/views/app/books/book-summary';

import { loadGrantedRoutes } from './access-policy';
import { registerPersonnelPages } from './personnel-page';
import { withShellPages } from './shell-pages';

/** 授权加载失败时由登录流程处理异常，禁止启用前端静态菜单。 */
async function generateAccess(options: GenerateMenuAndRoutesOptions) {
  const pageMap: ComponentRecordType = import.meta.glob('../views/**/*.vue');
  bindPersonnelSession();
  registerPersonnelPages(pageMap);
  const routes = await loadGrantedRoutes(fetchNavigation);

  return generateAccessible('backend', {
    ...options,
    fetchMenuListAsync: async () => withShellPages(presentBooksRoute(routes)),
    forbiddenComponent: () => import('#/views/_core/fallback/forbidden.vue'),
    layoutMap: { BasicLayout },
    pageMap,
  });
}

export { generateAccess };
