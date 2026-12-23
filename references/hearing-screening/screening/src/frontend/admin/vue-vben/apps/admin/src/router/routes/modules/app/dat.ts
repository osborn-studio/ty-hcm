import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';
import { $t } from '#/locales';

// 检测数据管理（DAT）路由：受试记录工作台（场次/列表/编辑/导出）+ 检测录入整页（隐藏路由，行内进入）
const dat: RouteRecordRaw[] = [
  {
    path: '/dat',
    name: 'DatManagement',
    component: BasicLayout,
    redirect: '/dat/subjects',
    meta: {
      order: 2008,
      icon: 'lucide:clipboard-list',
      title: $t('menu.dat.moduleName'),
      keepAlive: true,
      authority: [
        'sys:platform_admin',
        'sys:tenant_manager',
        'tenant:organizer',
      ],
    },
    children: [
      {
        // 受试记录列表（场次工作台）
        path: 'subjects',
        name: 'DatSubjectManagement',
        meta: {
          order: 1,
          icon: 'lucide:users',
          title: $t('menu.dat.subjects'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
          ],
        },
        component: () => import('#/views/app/dat/index.vue'),
      },
      {
        // 检测录入整页（菜单隐藏，经列表行内进入；activityCode 经 query 携带）
        path: 'subjects/:id/entry',
        name: 'DatTestEntry',
        meta: {
          hideInMenu: true,
          title: $t('menu.dat.testEntry'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
          ],
        },
        component: () => import('#/views/app/dat/entry/index.vue'),
      },
    ],
  },
];

export default dat;
