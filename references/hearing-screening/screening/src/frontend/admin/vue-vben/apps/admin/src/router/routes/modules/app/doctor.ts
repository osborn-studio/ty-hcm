import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';
import { $t } from '#/locales';

// 医生端路由（计划 367700 任务 0005）：工作台/受试者识别/检测录入/结果查看
const doctor: RouteRecordRaw[] = [
  {
    path: '/doctor',
    name: 'DoctorManagement',
    component: BasicLayout,
    redirect: '/doctor/dashboard',
    meta: {
      order: 2050,
      icon: 'lucide:stethoscope',
      title: $t('menu.doctor.moduleName'),
      keepAlive: true,
      authority: ['tenant:doctor'],
    },
    children: [
      {
        // 检测工作台（首页）
        path: 'dashboard',
        name: 'DoctorDashboard',
        meta: {
          order: 1,
          icon: 'lucide:view-dashboard',
          title: $t('menu.doctor.dashboard'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
            'tenant:doctor',
          ],
        },
        component: () => import('#/views/app/doctor/dashboard/index.vue'),
      },
      {
        // 受试者识别（扫码/手动输入 HS 编号）
        path: 'scan',
        name: 'DoctorScan',
        meta: {
          hideInMenu: true,
          title: $t('menu.doctor.scan'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
            'tenant:doctor',
          ],
        },
        component: () => import('#/views/app/doctor/scan/index.vue'),
      },
      {
        // 受试者识别 + 检测类型
        path: 'scan/:type',
        name: 'DoctorScanType',
        meta: {
          hideInMenu: true,
          title: $t('menu.doctor.scanType'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
            'tenant:doctor',
          ],
        },
        component: () => import('#/views/app/doctor/scan/index.vue'),
      },
      {
        // 听阈检测录入
        path: 'audiometry/:subjectId',
        name: 'DoctorAudiometry',
        meta: {
          hideInMenu: true,
          title: $t('menu.doctor.audiometry'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
            'tenant:doctor',
          ],
        },
        component: () => import('#/views/app/doctor/audiometry/index.vue'),
      },
      {
        // 言语检测录入
        path: 'speech/:subjectId',
        name: 'DoctorSpeech',
        meta: {
          hideInMenu: true,
          title: $t('menu.doctor.speech'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
            'tenant:doctor',
          ],
        },
        component: () => import('#/views/app/doctor/speech/index.vue'),
      },
      {
        // OAE+阻抗检测录入
        path: 'oae/:subjectId',
        name: 'DoctorOAE',
        meta: {
          hideInMenu: true,
          title: $t('menu.doctor.oae'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
            'tenant:doctor',
          ],
        },
        component: () => import('#/views/app/doctor/oae/index.vue'),
      },
      {
        // 耳镜检查录入
        path: 'otoscopy/:subjectId',
        name: 'DoctorOtoscopy',
        meta: {
          hideInMenu: true,
          title: $t('menu.doctor.otoscopy'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
            'tenant:doctor',
          ],
        },
        component: () => import('#/views/app/doctor/otoscopy/index.vue'),
      },
      {
        // 全量结果查看 + 打印
        path: 'result/:subjectId',
        name: 'DoctorResult',
        meta: {
          hideInMenu: true,
          title: $t('menu.doctor.result'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
            'tenant:doctor',
          ],
        },
        component: () => import('#/views/app/doctor/result/index.vue'),
      },
    ],
  },
];

export default doctor;
