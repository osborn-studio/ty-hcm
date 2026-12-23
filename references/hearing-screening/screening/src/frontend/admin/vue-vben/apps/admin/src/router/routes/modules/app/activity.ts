import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';

// 听筛活动管理路由（accessMode=frontend：authority 为角色码或权限点码）
const activity: RouteRecordRaw[] = [
  {
    path: '/activity',
    name: 'ActivityManagement',
    component: BasicLayout,
    redirect: '/activity/list',
    meta: {
      order: 1400,
      icon: 'lucide:calendar-check',
      title: '活动管理',
      authority: ['sys:platform_admin', 'activity:list'],
    },
    children: [
      {
        path: 'list',
        name: 'ActivityList',
        meta: {
          title: '活动列表',
          authority: ['sys:platform_admin', 'activity:list'],
        },
        component: () => import('#/views/app/activity/index.vue'),
      },
    ],
  },
];

export default activity;
