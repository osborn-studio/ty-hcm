import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';

// 回访预约管理路由（accessMode=frontend：authority 为角色码或权限点码）
const fol: RouteRecordRaw[] = [
  {
    path: '/fol',
    name: 'FolManagement',
    component: BasicLayout,
    redirect: '/fol/list',
    meta: {
      order: 1450,
      icon: 'lucide:phone-call',
      title: '回访预约',
      authority: ['sys:platform_admin', 'followup:list'],
    },
    children: [
      {
        path: 'list',
        name: 'FolList',
        meta: {
          title: '待回访名单',
          authority: ['sys:platform_admin', 'followup:list'],
        },
        component: () => import('#/views/app/fol/index.vue'),
      },
    ],
  },
];

export default fol;
