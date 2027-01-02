// 本人修改密码的页面。服务器的菜单里没有，由头像菜单进入。
import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';

import { PASSWORD_PATH } from '../login-pages';

/** 要先登录，照常经过登录和权限守卫。 */
const passwordRoutes: RouteRecordRaw[] = [
  {
    component: BasicLayout,
    meta: {
      // 名称和下面的页面相同，顶部不重复写。
      hideInBreadcrumb: true,
      hideInMenu: true,
      title: 'password.title',
    },
    name: 'PasswordRoot',
    path: '/password',
    redirect: PASSWORD_PATH,
    children: [
      {
        // 填过的密码不缓存，也不留页签。
        name: 'ChangePassword',
        path: PASSWORD_PATH,
        component: () => import('#/views/app/password/index.vue'),
        meta: {
          hideInTab: true,
          title: 'password.title',
        },
      },
    ],
  },
];

export { passwordRoutes };
