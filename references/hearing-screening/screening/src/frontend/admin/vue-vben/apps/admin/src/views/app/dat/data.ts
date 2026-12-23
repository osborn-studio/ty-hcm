/**
 * DAT 列表页数据装配（计划 555193 任务 0004；计划 394979 列精简改造）
 * 列表列为静态三列（受试者编号/签到时间/旅程状态，PRD v1.4 §5.5 规则 1）+ 操作列。
 * 九分组动态列随需求变更移出列表，字段基线由导出与行内入口（抽屉/录入页）承载。
 */
import type {
  screeningservicev1_AnswerCell,
  screeningservicev1_SubjectRecord,
  screeningservicev1_SubjectRowData,
} from '#/api';

import { $t } from '@vben/locales';

// 列表行对象：受试记录字段 + 行内附加数据（_answers/_deviceFileCount）
export type DatRow = Record<string, any> & screeningservicev1_SubjectRecord;

// 批量行数据摊平：subjectId → { _answers/_deviceFileCount }
// 操作列的"答卷详情"抽屉与"设备文件"计数提示依赖该附加数据（批量读防 N+1）
export function flattenRowData(
  items: screeningservicev1_SubjectRowData[],
): Map<number, Record<string, any>> {
  const map = new Map<number, Record<string, any>>();
  // 按受试记录 ID 建摊平索引
  for (const item of items ?? []) {
    map.set(item.subjectId ?? 0, {
      _answers: (item.answers ?? []) as screeningservicev1_AnswerCell[],
      _deviceFileCount: item.deviceFileCount ?? 0,
    });
  }
  return map;
}

// 列表列构建：序号 + 受试者编号/签到时间/筛查时间/旅程状态/是否接受回访 + 操作（静态单级表头，PRD v1.4）
export function buildDatColumns(): any[] {
  return [
    { fixed: 'left', type: 'seq', width: 50 },
    { field: 'subjectNo', minWidth: 130, title: $t('page.dat.subjectNo') },
    {
      field: 'createdAt',
      formatter: 'formatDateTime',
      minWidth: 140,
      title: $t('page.dat.createdAt'),
    },
    {
      field: 'screenedAt',
      formatter: 'formatDateTime',
      minWidth: 140,
      title: $t('page.dat.screenedAt'),
    },
    {
      field: 'journeyStatus',
      minWidth: 100,
      slots: { default: 'journeyStatus' },
      title: $t('page.dat.journeyStatus'),
    },
    {
      field: 'acceptFollowUp',
      minWidth: 100,
      slots: { default: 'acceptFollowUp' },
      title: $t('page.dat.acceptFollowUp'),
    },
    {
      field: 'action',
      fixed: 'right',
      slots: { default: 'action' },
      title: $t('ui.table.action'),
      width: 150,
    },
  ];
}
