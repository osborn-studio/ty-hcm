import type { VbenFormProps } from '@vben/common-ui';

import type { VxeGridProps } from '#/adapter/vxe-table';
import type { screeningservicev1_RptReportListRow } from '#/api';

import { $t } from '@vben/locales';

import { reportStatusList } from '#/api';

// PDF 报告检索页配置抽离(计划 529525 任务 0003,契约 §2.1)

// 报告列表行类型别名(受试记录主行+最新报告摘要)
export type ReportRow = screeningservicev1_RptReportListRow;

// 搜索表单:关键字/完成检测时间窗/报告状态(场次选择器在页头独立承载,对齐 DAT 范式)
export const reportFormOptions: VbenFormProps = {
  collapsed: false,
  showCollapseButton: false,
  submitOnEnter: true,
  schema: [
    {
      component: 'Input',
      fieldName: 'keyword',
      label: $t('page.report.keyword'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'RangePicker',
      fieldName: 'screenedRange',
      label: $t('page.report.screenedAt'),
      componentProps: {
        allowClear: true,
        showTime: false,
      },
    },
    {
      component: 'Select',
      fieldName: 'report_status',
      label: $t('page.report.reportStatus'),
      componentProps: {
        options: reportStatusList,
        placeholder: $t('ui.placeholder.select'),
        allowClear: true,
      },
    },
  ],
};

// 表格列:受试字段 + 最新报告状态/时间 + 操作列(slot 于 index.vue 实现)
export const reportGridColumns: VxeGridProps<ReportRow>['columns'] = [
  { type: 'seq', width: 50 },
  { title: $t('page.report.subjectNo'), field: 'subjectNo', minWidth: 140 },
  {
    title: $t('page.report.name'),
    field: 'name',
    minWidth: 90,
    slots: { default: 'name' },
  },
  {
    title: $t('page.report.journeyStatus'),
    field: 'journeyStatus',
    width: 110,
    slots: { default: 'journey' },
  },
  {
    title: $t('page.report.screenedAt'),
    field: 'screenedAt',
    formatter: 'formatDateTime',
    width: 140,
  },
  {
    title: $t('page.report.latestReport'),
    field: 'latestReport.status',
    minWidth: 130,
    slots: { default: 'reportStatus' },
  },
  {
    title: $t('page.report.latestGeneratedAt'),
    field: 'latestReport.finishedAt',
    formatter: 'formatDateTime',
    width: 140,
  },
  {
    title: $t('ui.table.action'),
    field: 'action',
    fixed: 'right',
    slots: { default: 'action' },
    width: 220,
  },
];
