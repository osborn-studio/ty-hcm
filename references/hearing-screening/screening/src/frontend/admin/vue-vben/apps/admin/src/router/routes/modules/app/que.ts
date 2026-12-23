import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';
import { $t } from '#/locales';

const que: RouteRecordRaw[] = [
  {
    path: '/que',
    name: 'QueManagement',
    component: BasicLayout,
    redirect: '/que/problems',
    meta: {
      order: 2006,
      icon: 'lucide:clipboard-list',
      title: $t('menu.que.moduleName'),
      keepAlive: true,
      authority: [
        'sys:platform_admin',
        'sys:tenant_manager',
        'tenant:organizer',
      ],
    },
    children: [
      {
        path: 'problems',
        name: 'ProblemBankManagement',
        meta: {
          order: 1,
          icon: 'lucide:circle-help',
          title: $t('menu.que.problemBank'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
          ],
        },
        component: () => import('#/views/app/que/problem/index.vue'),
      },
      {
        path: 'problem-tags',
        name: 'ProblemTagManagement',
        meta: {
          order: 2,
          icon: 'lucide:tags',
          title: $t('menu.que.problemTag'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
          ],
        },
        component: () => import('#/views/app/que/problem-tag/index.vue'),
      },
      {
        path: 'questionnaires',
        name: 'QuestionnaireManagement',
        meta: {
          order: 3,
          icon: 'lucide:file-text',
          title: $t('menu.que.questionnaire'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
          ],
        },
        component: () => import('#/views/app/que/questionnaire/index.vue'),
      },
      {
        path: 'questionnaire/:id/editor',
        name: 'QuestionnaireEditor',
        meta: {
          hideInMenu: true,
          title: $t('page.que.questionnaire.editor'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
          ],
        },
        component: () => import('#/views/app/que/questionnaire/editor.vue'),
      },
    ],
  },
];

export default que;
