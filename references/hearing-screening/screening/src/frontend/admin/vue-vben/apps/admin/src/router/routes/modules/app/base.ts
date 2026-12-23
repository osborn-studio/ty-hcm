import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';
import { $t } from '#/locales';

// 基础管理：原"系统管理"重命名，URL 从 /system 改为 /base（计划 166475）
const base: RouteRecordRaw[] = [
  {
    path: '/base',
    name: 'BasicManagement',
    component: BasicLayout,
    redirect: '/base/dict',
    meta: {
      order: 9100,
      icon: 'lucide:folder-tree',
      title: '基础管理',
      keepAlive: true,
      authority: ['sys:platform_admin', 'sys:tenant_manager'],
    },
    children: [
      {
        path: 'dict',
        name: 'DictManagement',
        meta: {
          order: 1,
          icon: 'lucide:library-big',
          title: $t('menu.system.dict'),
          authority: ['sys:platform_admin'],
        },
        component: () => import('#/views/app/system/dict/index.vue'),
      },
      {
        path: 'files',
        name: 'FileManagement',
        meta: {
          order: 2,
          icon: 'lucide:file-search',
          title: $t('menu.system.file'),
          authority: ['sys:platform_admin', 'sys:tenant_manager'],
        },
        component: () => import('#/views/app/system/file/index.vue'),
      },
      {
        path: 'tasks',
        name: 'TaskManagement',
        meta: {
          order: 3,
          icon: 'lucide:list-todo',
          title: $t('menu.system.task'),
          authority: ['sys:platform_admin', 'sys:tenant_manager'],
        },
        component: () => import('#/views/app/system/task/index.vue'),
      },
      {
        path: 'login-policies',
        name: 'LoginPolicyManagement',
        meta: {
          order: 4,
          icon: 'lucide:shield-x',
          title: $t('menu.system.loginPolicy'),
          authority: ['sys:platform_admin'],
        },
        component: () =>
          import('#/views/app/system/login_policy/index.vue'),
      },
      {
        path: 'languages',
        name: 'LanguageManagement',
        meta: {
          order: 5,
          icon: 'lucide:globe',
          title: $t('menu.system.language'),
          authority: ['sys:platform_admin'],
        },
        component: () =>
          import('#/views/app/system/language/index.vue'),
      },
    ],
  },
];

export default base;
