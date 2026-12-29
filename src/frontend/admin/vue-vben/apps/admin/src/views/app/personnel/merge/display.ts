// 图 38 对照按员工详情所在档案固定左右顺序，与拟保留哪一份无关。
import type { Job, Mode, RecordLine } from './pair';
import type { Context } from './review';

import { $t } from '@vben/locales';

import { screenValue } from '../roster-daily';
import { workPeriod } from './review';

// 档案办理与在职资料更正分开，允许核对已离职工作。
export function mergeActions(row: RecordLine, current: boolean) {
  if (!current) return [];
  const actions = [];
  if (row.actions?.includes('MERGE')) actions.push('merge');
  if (row.actions?.includes('SPLIT')) actions.push('undoMerge');
  return actions;
}

// 只可撤销能唯一定位到的那次合并。
export function splitTarget(row: RecordLine) {
  const numbers = Object.keys(row.splitRevisions ?? {});
  if (numbers.length === 1) return { personNo: numbers[0] };
}

// 文案集中在本卡语言包。
export function text(key: string) {
  return $t(`personnelMerge.${key}`);
}

// 资料种类只显示获权名称。
function kind(row: RecordLine) {
  const value = row.fields?.['identity.kind'];
  if (!value) return;
  if (value === 'CN_ID' || value === 'PASSPORT')
    return $t(`personnelProfile.${value}`);
  return row.names?.['identity.kind'] || $t('personnelDetail.otherDocument');
}

// 门店和岗位只显示名称。
export function position(row: RecordLine) {
  return ['store', 'position']
    .map((key) => screenValue(row, key, ''))
    .filter(Boolean)
    .join(' · ');
}

// 本次获权原号只从展示接口读取。
function identity(available?: string, number?: string) {
  if (available === 'AVAILABLE') return number;
  if (available) return $t('personnelProfile.missing');
}

// 工号和日期按原工作逐项列出。
function jobs(
  values: Job[] | undefined,
  format: (job: Job) => string | undefined,
) {
  return values?.map(format).filter(Boolean).join('\n');
}

// 依据档案位置读取本方的展示回执。
function source(row: RecordLine, context?: Context) {
  const pair = context?.pair;
  const from = row.personNo === pair?.fromNumber;
  const archive = from ? pair?.fromArchive : pair?.toArchive;
  const use = from ? pair?.fromUse : pair?.toUse;
  const number = from
    ? context?.identity.fromIdentity
    : context?.identity.toIdentity;
  return { archive, use, number };
}

// 统一组织单侧展示值，既不显示账号定位也不显示原始公司键。
function column(row: RecordLine, context?: Context) {
  const { archive, use, number } = source(row, context);
  return {
    name: archive?.name || row.fields?.name, // 姓名
    staffNo:
      jobs(archive?.jobs, (job) => job.staffNumber) || row.fields?.staffNo, // 工号
    phone: row.fields?.phone, // 手机
    kind: kind(row),
    identity: identity(use, number), // 当次证件
    company: screenValue(row, 'company', ''),
    position: position(row), // 工作
    period: jobs(archive?.jobs, (job) =>
      workPeriod(job, $t('personnelDetail.present')),
    ), // 在职时间
    status: row.names?.status || row.fields?.status, // 员工状态
    account: archive?.activeBindings?.length ? text('active') : undefined, // 账号
  };
}

// 无权内容整行省略。
export function comparison(
  here: RecordLine,
  other: RecordLine,
  context?: Context,
) {
  const left = column(here, context);
  const right = column(other, context);
  const keys = Object.keys(left) as (keyof typeof left)[];
  return keys
    .filter((key) => left[key] || right[key])
    .map((key) => ({ key, left: left[key], right: right[key] }));
}

// 续办只认当前档案的原稿，不靠旧工号或姓名重新推断。
export function drafts(row: RecordLine, split: boolean) {
  return (row.recordDrafts ?? []).flatMap((receipt) => {
    const { caseId, revisionId, revisionNo, version } = receipt;
    const { kind, fromNumber, toNumber } = receipt;
    if (!caseId || !revisionId || !revisionNo || !version) return [];
    if (!fromNumber || !toNumber || kind !== (split ? 'SPLIT' : 'MERGE'))
      return [];
    const from = row.personNo === fromNumber;
    if (!from && row.personNo !== toNumber) return [];
    const keep = from ? 'keepOther' : 'keepHere';
    const mode: Mode = split ? 'split' : keep;
    const other = { personNo: from ? toNumber : fromNumber };
    return [{ mode, receipt, other }];
  });
}

// 仅按名册实际在职状态和合并历史提示阻断，不按卡号片段推测是否同卡。
export function precheck(here: RecordLine, other?: RecordLine) {
  if (!other) return;
  const rows = [here, other];
  if (rows.some((row) => Object.keys(row.splitRevisions ?? {}).length > 0))
    return 'merged';
  const active = new Set([
    'ACTIVE',
    'PROBATION',
    'REGULAR',
    '在职',
    '正式',
    '试用期',
  ]);
  if (!rows.every((row) => active.has(row.fields?.status ?? ''))) return;
  const company = here.fields?.company;
  if (company && company === other.fields?.company) return 'sameCompany';
}

// 合并后的公司现号必须按获权名称说明。
export function companyName(
  company: string | undefined,
  here: RecordLine,
  other?: RecordLine,
) {
  if (!company) return;
  return [here, other].find((row) => row?.fields?.company === company)?.names
    ?.company;
}
