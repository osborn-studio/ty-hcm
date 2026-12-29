// 员工端只读安排、流程步骤和补交对照。
import type { EntryData } from './shared/fields';
import type { Entry } from './workflow';

import { entryFields, entryMaterials, materialName } from './shared/fields';
import { entryLabel, entryValue } from './shared/labels';

type Offer = Partial<NonNullable<Entry['offer']>>;

// 工资保持原始十进制字符串，单位使用业务名称。
function pay(offer: Offer) {
  if (!offer.amount) return;
  const unit = offer.unit?.toLowerCase().replace(/ly$/, '');
  const period =
    unit && ['day', 'hour', 'month'].includes(unit)
      ? `/${entryLabel(unit)}`
      : '';
  return [offer.amount, offer.currency].filter(Boolean).join(' ') + period;
}

// 只按公开字段顺序选取名称，不回退为内部编号。
export function offerRows(offer?: null | Offer) {
  // 已办结的旧单可能没有可读安排，仍可切换至待办的新单。
  if (!offer) return [];
  const names = offer.names ?? {};
  const rows = {
    company: names.company,
    store: names.store,
    position: names.position,
    department: names.department,
    worksite: names.worksite,
    supervisor: names.supervisor,
    employment: names.employment ?? names.relation,
    start: offer.start,
    probationEnd: offer.noProbation
      ? entryLabel('noProbation')
      : offer.probationEnd,
    amount: pay(offer),
  };
  return Object.entries(rows).flatMap(([key, value]) =>
    value ? [{ key, value }] : [],
  );
}

// 按本人可见阶段定位，不披露内部受阻原因。
export function entryProgress(stage = '') {
  if (stage === 'COMPLETED') return 4;
  if (['ARRIVAL', 'BLOCKED', 'DATE_BLOCKED', 'TERMINATED'].includes(stage))
    return 3;
  if (
    [
      'APPROVAL_BLOCKED',
      'APPROVING',
      'DATE_APPROVING',
      'DATE_PENDING',
      'PENDING',
      'RESULT_UNKNOWN',
    ].includes(stage)
  )
    return 2;
  return ['RETURNED', 'VERIFY'].includes(stage) ? 1 : 0;
}

// 分面缺件指向上传，其余资料指向本人填写。
export function stepFor(key: string) {
  return /^(?:ID_|BANK_CARD|REGISTRATION|MATERIALS)|\.photo$/.test(key) ? 2 : 1;
}

// 采用原记录的时区，不用设备所在地换算公司业务日期。
export function displayTime(at?: string) {
  return at?.slice(0, 16).replace('T', ' ') ?? '';
}

// 补交时未退回项目单列，已收材料用名称和序号。
export function approvedRows(data: EntryData) {
  const fields = entryFields(data).filter(
    (row) => !row.editable && !data.reasons?.[row.key],
  );
  const photos = entryMaterials(data).filter(
    (row) => row.present && !row.editable && !data.reasons?.[row.key],
  );
  return [
    ...fields.map((row) => ({
      key: row.key,
      value: entryValue(row.key, row.value) ?? '',
    })),
    ...photos.map((row) => ({
      key: row.category,
      value: materialName(entryLabel(row.category), 1),
    })),
  ];
}
