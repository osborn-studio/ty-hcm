import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';
import { $t } from '#/locales';

const routes: RouteRecordRaw[] = [
  {
    name: 'Dashboard',
    path: '/dashboard',
    component: BasicLayout,
    meta: {
      icon: 'lucide:layout-dashboard',
      order: -1,
      title: $t('page.dashboard.title'),
      // 主办方 + 店员可见首页看板；医生(tenant:doctor)不在 HOM，登录落地医生工作台(OQ-3)
      authority: [
        'sys:platform_admin',
        'sys:tenant_manager',
        'tenant:organizer',
        'tenant:clerk',
      ],
    },

    children: [
      {
        name: 'Analytics',
        path: '/analytics',
        component: () => import('#/views/dashboard/analytics/index.vue'),
        meta: {
          affixTab: true,
          icon: 'lucide:area-chart',
          title: $t('page.dashboard.analytics'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
            'tenant:clerk',
          ],
        },
      },
    ],
  },
];

export default routes;
