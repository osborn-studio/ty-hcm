import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';
import { $t } from '#/locales';

// 检测报告管理模块路由(计划 529525 任务 0002,PRD RPT-R10/R11):
// - XML 报告检索 = 原【设备文件】页面整体迁移承载(D-08),route name 保留
//   "DeviceFileManagement"(DAT 行内跳转具名依赖,红线禁改名),物理目录不动;
// - PDF 报告检索为本模块新页(RPT-02)。
const report: RouteRecordRaw[] = [
  {
    path: '/report',
    name: 'ReportManagement',
    component: BasicLayout,
    redirect: '/report/xml-files',
    meta: {
      // order 2009:紧随 dat(2008),不复用 device 腾出的 2007(与 tst 既有冲突)
      order: 2009,
      icon: 'lucide:file-text',
      title: $t('menu.report.moduleName'),
      keepAlive: true,
      authority: [
        'sys:platform_admin',
        'sys:tenant_manager',
        'tenant:organizer',
      ],
    },
    children: [
      {
        path: 'xml-files',
        // 保留原设备文件页面 route name(DAT 跳转硬依赖,RD-06/AC-03)
        name: 'DeviceFileManagement',
        meta: {
          order: 1,
          icon: 'lucide:file-audio',
          title: $t('menu.report.xmlReport'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
          ],
        },
        component: () => import('#/views/app/device-file/index.vue'),
      },
      {
        path: 'pdf',
        name: 'ReportPdfManagement',
        meta: {
          order: 2,
          icon: 'lucide:file-check',
          title: $t('menu.report.pdfReport'),
          authority: [
            'sys:platform_admin',
            'sys:tenant_manager',
            'tenant:organizer',
          ],
        },
        component: () => import('#/views/app/report/pdf/index.vue'),
      },
    ],
  },
];

export default report;
