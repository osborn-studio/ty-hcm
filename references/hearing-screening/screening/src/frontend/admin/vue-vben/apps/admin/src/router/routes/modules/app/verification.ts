import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';
import { $t } from '#/locales';

// 门店核销管理路由（accessMode=frontend：authority 命中其一即可见；主办方全量 + 店员限本店由服务端绑定驱动）
const verification: RouteRecordRaw[] = [
  {
    path: '/verification',
    name: 'VerificationManagement',
    component: BasicLayout,
    redirect: '/verification/pending',
    meta: {
      order: 1600,
      icon: 'lucide:badge-check',
      title: $t('menu.verification.moduleName'),
      authority: [
        'sys:platform_admin',
        'sys:tenant_manager',
        'verification:list',
      ],
    },
    children: [
      {
        path: 'pending',
        name: 'VerificationPending',
        meta: {
          title: $t('menu.verification.pending'),
          authority: ['sys:platform_admin', 'verification:list'],
        },
        component: () => import('#/views/app/verification/pending/index.vue'),
      },
      {
        path: 'records',
        name: 'VerificationRecords',
        meta: {
          title: $t('menu.verification.records'),
          authority: ['sys:platform_admin', 'verification:list'],
        },
        component: () => import('#/views/app/verification/records/index.vue'),
      },
      {
        // 优惠券发放记录（CV-03，门店核销菜单下二级菜单）
        path: 'coupon-issues',
        name: 'VerificationCouponIssues',
        meta: {
          title: $t('menu.verification.couponIssues'),
          authority: ['sys:platform_admin', 'sys:tenant_manager', 'coupon:list'],
        },
        component: () =>
          import('#/views/app/verification/coupon-issues/index.vue'),
      },
    ],
  },
];

export default verification;
