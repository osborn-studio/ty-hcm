import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';
import { $t } from '#/locales';

// 门店管理路由（accessMode=frontend：authority 为角色码或权限点码，命中其一即可见）
const store: RouteRecordRaw[] = [
  {
    path: '/store',
    name: 'StoreManagement',
    component: BasicLayout,
    redirect: '/store/list',
    meta: {
      order: 1500,
      icon: 'lucide:store',
      title: $t('menu.store.moduleName'),
      authority: ['sys:platform_admin', 'store:list'],
    },
    children: [
      {
        path: 'list',
        name: 'StoreList',
        meta: {
          title: $t('menu.store.list'),
          authority: ['sys:platform_admin', 'store:list'],
        },
        component: () => import('#/views/app/store/index.vue'),
      },
      {
        // 门店员工管理（独立账号体系，对齐物业端 property_staff 模式）
        path: 'staff',
        name: 'StoreStaffManagement',
        meta: {
          title: '门店员工管理',
          authority: ['sys:platform_admin', 'store-staff:list'],
        },
        component: () =>
          import('#/views/app/store/store-staff/index.vue'),
      },
    ],
  },
];

export default store;
