import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';
import { $t } from '#/locales';

// 听力测试管理（TST）路由：测试库（类型/条目）+ 测试组合（含条目编排器）
const tst: RouteRecordRaw[] = [
  {
    path: '/tst',
    name: 'TstManagement',
    component: BasicLayout,
    redirect: '/tst/test-types',
    meta: {
      order: 2007,
      icon: 'lucide:ear',
      title: $t('menu.tst.moduleName'),
      keepAlive: true,
      authority: [
        'sys:platform_admin',
        'sys:tenant_manager',
        'tenant:organizer',
      ],
    },
    children: [
      {
        // 测试类型
        path: 'test-types',
        name: 'TstTestTypeManagement',
        meta: {
          order: 1,
          icon: 'lucide:layers',
          title: $t('menu.tst.testType'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
          ],
        },
        component: () => import('#/views/app/tst/test-type/index.vue'),
      },
      {
        // 测试条目（含 XML 映射配置与预览）
        path: 'test-items',
        name: 'TstTestItemManagement',
        meta: {
          order: 2,
          icon: 'lucide:list-checks',
          title: $t('menu.tst.testItem'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
          ],
        },
        component: () => import('#/views/app/tst/test-item/index.vue'),
      },
      {
        // 测试组合
        path: 'test-combos',
        name: 'TstTestComboManagement',
        meta: {
          order: 3,
          icon: 'lucide:combine',
          title: $t('menu.tst.testCombo'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
          ],
        },
        component: () => import('#/views/app/tst/test-combo/index.vue'),
      },
      {
        // 组合条目编排器（分组勾选+拖拽排序），菜单隐藏，经组合列表进入
        path: 'test-combo/:id/editor',
        name: 'TstTestComboEditor',
        meta: {
          hideInMenu: true,
          title: $t('menu.tst.testCombo'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
          ],
        },
        component: () => import('#/views/app/tst/test-combo/editor.vue'),
      },
    ],
  },
];

export default tst;
