import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';
import { $t } from '#/locales';

// 系统管理：合并原租户管理、组织人员、权限管理、站内消息、日志审计
// 各子模块以无路径分组节点组织为三级侧边栏子菜单（计划 166475）
const system: RouteRecordRaw[] = [
  {
    path: '/system',
    name: 'SystemManagement',
    component: BasicLayout,
    redirect: '/system/tenant/members',
    meta: {
      order: 9000,
      icon: 'lucide:settings',
      title: '系统管理',
      authority: ['sys:platform_admin', 'sys:tenant_manager'],
    },
    children: [
      // ── 租户管理 ──
      {
        path: '',
        name: 'SystemTenantGroup',
        redirect: '/system/tenant/members',
        meta: {
          order: 1,
          icon: 'lucide:building',
          title: '租户管理',
          authority: ['sys:platform_admin'],
        },
        children: [
          {
            path: 'tenant/members',
            name: 'TenantMemberManagement',
            meta: {
              order: 1,
              icon: 'lucide:users',
              title: $t('menu.tenant.member'),
              authority: ['sys:platform_admin'],
            },
            component: () => import('#/views/app/tenant/tenant/index.vue'),
          },
        ],
      },
      // ── 组织人员 ──
      {
        path: '',
        name: 'SystemOpmGroup',
        redirect: '/system/opm/users',
        meta: {
          order: 2,
          icon: 'lucide:users',
          title: '组织人员',
          authority: ['sys:platform_admin', 'sys:tenant_manager'],
        },
        children: [
          {
            path: 'opm/org-units',
            name: 'OrgUnitManagement',
            meta: {
              order: 1,
              icon: 'lucide:layers',
              title: $t('menu.opm.orgUnit'),
              authority: ['sys:platform_admin', 'sys:tenant_manager'],
            },
            component: () => import('#/views/app/opm/org_unit/index.vue'),
          },
          {
            path: 'opm/positions',
            name: 'PositionManagement',
            meta: {
              order: 2,
              icon: 'lucide:briefcase',
              title: $t('menu.opm.position'),
              authority: ['sys:platform_admin', 'sys:tenant_manager'],
            },
            component: () => import('#/views/app/opm/position/index.vue'),
          },
          {
            path: 'opm/users',
            name: 'UserManagement',
            meta: {
              order: 3,
              icon: 'lucide:user',
              title: $t('menu.opm.user'),
              authority: ['sys:platform_admin', 'sys:tenant_manager'],
            },
            component: () =>
              import('#/views/app/opm/user/list/index.vue'),
          },
          {
            path: 'opm/users/detail/:id',
            name: 'UserDetail',
            meta: {
              hideInMenu: true,
              title: $t('menu.opm.userDetail'),
              authority: ['sys:platform_admin', 'sys:tenant_manager'],
            },
            component: () =>
              import('#/views/app/opm/user/detail/index.vue'),
          },
        ],
      },
      // ── 权限管理 ──
      {
        path: '',
        name: 'SystemPermissionGroup',
        redirect: '/system/permission/codes',
        meta: {
          order: 3,
          icon: 'lucide:shield-check',
          title: '权限管理',
          authority: ['sys:platform_admin', 'sys:tenant_manager'],
        },
        children: [
          {
            path: 'permission/codes',
            name: 'PermissionPointManagement',
            meta: {
              order: 1,
              icon: 'lucide:shield-ellipsis',
              title: $t('menu.permission.permission'),
              authority: ['sys:platform_admin'],
            },
            component: () =>
              import('#/views/app/permission/permission/index.vue'),
          },
          {
            path: 'permission/menus',
            name: 'MenuManagement',
            meta: {
              order: 2,
              icon: 'lucide:square-menu',
              title: $t('menu.permission.menu'),
              authority: ['sys:platform_admin'],
            },
            component: () =>
              import('#/views/app/permission/menu/index.vue'),
          },
          {
            path: 'permission/apis',
            name: 'APIManagement',
            meta: {
              order: 3,
              icon: 'lucide:route',
              title: $t('menu.permission.api'),
              authority: ['sys:platform_admin'],
            },
            component: () =>
              import('#/views/app/permission/api/index.vue'),
          },
          {
            path: 'permission/roles',
            name: 'RoleManagement',
            meta: {
              order: 4,
              icon: 'lucide:shield-user',
              title: $t('menu.permission.role'),
              authority: ['sys:platform_admin', 'sys:tenant_manager'],
            },
            component: () =>
              import('#/views/app/permission/role/index.vue'),
          },
        ],
      },
      // ── 站内消息 ──
      {
        path: '',
        name: 'SystemMessageGroup',
        redirect: '/system/internal-message/messages',
        meta: {
          order: 4,
          icon: 'lucide:mail',
          title: '站内消息',
          authority: ['sys:platform_admin', 'sys:tenant_manager'],
        },
        children: [
          {
            path: 'internal-message/messages',
            name: 'InternalMessageList',
            meta: {
              order: 1,
              icon: 'lucide:message-circle-more',
              title: $t('menu.internalMessage.internalMessage'),
              authority: ['sys:platform_admin', 'sys:tenant_manager'],
            },
            component: () =>
              import(
                '#/views/app/internal_message/message/index.vue'
              ),
          },
          {
            path: 'internal-message/categories',
            name: 'InternalMessageCategoryManagement',
            meta: {
              order: 2,
              icon: 'lucide:calendar-check',
              title: $t('menu.internalMessage.internalMessageCategory'),
              authority: ['sys:platform_admin'],
            },
            component: () =>
              import(
                '#/views/app/internal_message/category/index.vue'
              ),
          },
        ],
      },
      // ── 日志审计 ──
      {
        path: '',
        name: 'SystemLogGroup',
        redirect: '/system/log/login-audit-logs',
        meta: {
          order: 5,
          icon: 'lucide:logs',
          title: '日志审计',
          authority: ['sys:platform_admin'],
        },
        children: [
          {
            path: 'log/login-audit-logs',
            name: 'LoginAuditLog',
            meta: {
              order: 1,
              icon: 'lucide:user-lock',
              title: $t('menu.log.loginAuditLog'),
              authority: ['sys:platform_admin'],
            },
            component: () =>
              import('#/views/app/log/login_audit_log/index.vue'),
          },
          {
            path: 'log/api-audit-logs',
            name: 'ApiAuditLog',
            meta: {
              order: 2,
              icon: 'lucide:file-clock',
              title: $t('menu.log.apiAuditLog'),
              authority: ['sys:platform_admin'],
            },
            component: () =>
              import('#/views/app/log/api_audit_log/index.vue'),
          },
          {
            path: 'log/operation-audit-logs',
            name: 'OperationAuditLog',
            meta: {
              order: 3,
              icon: 'lucide:shield-ellipsis',
              title: $t('menu.log.operationAuditLog'),
              authority: ['sys:platform_admin'],
            },
            component: () =>
              import('#/views/app/log/operation_audit_log/index.vue'),
          },
          {
            path: 'log/data-access-audit-logs',
            name: 'DataAccessAuditLog',
            meta: {
              order: 4,
              icon: 'lucide:shield-check',
              title: $t('menu.log.dataAccessAuditLog'),
              authority: ['sys:platform_admin'],
            },
            component: () =>
              import(
                '#/views/app/log/data_access_audit_log/index.vue'
              ),
          },
          {
            path: 'log/permission-audit-logs',
            name: 'PermissionAuditLog',
            meta: {
              order: 5,
              icon: 'lucide:shield-alert',
              title: $t('menu.log.permissionAuditLog'),
              authority: ['sys:platform_admin'],
            },
            component: () =>
              import('#/views/app/log/permission_audit_log/index.vue'),
          },
        ],
      },
    ],
  },
];

export default system;
