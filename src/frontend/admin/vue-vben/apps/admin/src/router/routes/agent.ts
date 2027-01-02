// 两个 AI 工具页面。服务器的菜单里没有，由短码网址和头像菜单进入。
import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';
import { AGENT_LOGIN_PATH, AGENT_TOOLS_PATH } from '#/stores/agent/visit';

/** 都要先登录。不在基本路由名单里，照常经过登录和权限守卫。 */
const agentRoutes: RouteRecordRaw[] = [
  {
    component: BasicLayout,
    meta: {
      // 名称和下面的页面相同，顶部不重复写。
      hideInBreadcrumb: true,
      hideInMenu: true,
      title: 'agent.title',
    },
    name: 'AgentRoot',
    path: '/agent',
    redirect: AGENT_TOOLS_PATH,
    children: [
      {
        // 每次打开都重新输入和核对，不留页签，也不缓存。
        name: 'AgentLogin',
        path: AGENT_LOGIN_PATH,
        component: () => import('#/views/app/agent/login.vue'),
        meta: {
          hideInTab: true,
          title: 'agent.login.title',
        },
      },
      {
        // 本人登录过的电脑。
        name: 'AgentTools',
        path: AGENT_TOOLS_PATH,
        component: () => import('#/views/app/agent/tools.vue'),
        meta: {
          title: 'agent.title',
        },
      },
    ],
  },
];

export { agentRoutes };
