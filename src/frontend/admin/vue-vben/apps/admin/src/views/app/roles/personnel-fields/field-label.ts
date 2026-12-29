// 接口业务键只映射为本卡语言包名称，未知键不直接显示技术原文。
import { $t } from '@vben/locales';

import zh from '../../../../locales/langs/zh-CN/personnelFields.json';

// 语言包按职责和资料分别登记。
type LabelGroup = 'duties' | 'fields';
const labels = zh as Record<LabelGroup, Record<string, string>>;

// 服务端职责和带点的字段路径映射到语言包的叶子键。
const dutyKeys: Record<string, string> = {
  handle: 'operator',
  approvalView: 'approver',
  storeView: 'storeManager',
  arrivalView: 'arrivalConfirmer',
  selfView: 'employee',
};
const fieldKeys: Record<string, string> = {
  'identity.kind': 'identityType',
  'identity.number': 'identityNumber',
  'identity.photo': 'identityPhoto',
  'bank.name': 'bankName',
  'bank.number': 'bankCardNumber',
  'bank.holder': 'cardholder',
  'bank.photo': 'bankCardPhoto',
  registration: 'entryForm',
  date: 'dates',
  relation: 'employmentType',
  status: 'employeeStatus',
  'history.position': 'positionChanges',
  'history.salary': 'salaryChanges',
  balance: 'seatBalance',
  exemptReason: 'seatExemptReason',
  verified: 'verificationResult',
  opinion: 'approvalOpinion',
  absenceReason: 'noShowReason',
  handover: 'exitHandover',
  changeProof: 'proofMaterials',
  materials: 'otherMaterials',
};

// 已登记键走当前语言，后端直接返回的中文业务名原样展示。
export function fieldLabel(group: LabelGroup, value?: string) {
  if (!value) return $t('personnelFields.unset');
  const key = (group === 'duties' ? dutyKeys : fieldKeys)[value] ?? value;
  if (Object.hasOwn(labels[group], key))
    return $t(`personnelFields.${group}.${key}`);
  return /[\u3400-\u9FFF]/u.test(value) ? value : $t('personnelFields.unset');
}

// 单元格状态统一转换为看改业务用语。
export function cellLabel(value?: string) {
  const keys: Record<string, string> = {
    read: 'readOnly',
    write: 'readWrite',
  };
  const key = keys[value ?? ''] ?? 'none';
  return $t(`personnelFields.${key}`);
}

// 资料行按服务端首次出现顺序排列，不增加线稿没有的职责列。
export function matrixFields(columns: { cells?: Record<string, string> }[]) {
  const result: string[] = [];
  for (const column of columns) {
    // 每列可能只返回部分获权资料，合并时保持完整行集合。
    for (const field of Object.keys(column.cells ?? {})) {
      if (!result.includes(field)) result.push(field);
    }
  }
  return result;
}
