// 详情按查看日和选中公司重新取值，字段缺失时不生成标题或占位。
import type { DailyQuery, DailyRow } from '../roster-daily';

import { shallowRef } from 'vue';

import { dailySession, screenValue } from '../roster-daily';
import { rosterRoutes } from '../roster-routes';

const person = ['name', 'phone', 'identity.kind', 'identity.number']; // 自然人资料
const employment = ['relation', 'date', 'probationEnd', 'payGroup', 'status']; // 当前公司工作
const card = ['bank.name', 'bank.number', 'bank.holder']; // 共用工资卡
const labels: Record<string, string> = {
  'identity.kind': 'identityType', // 证件类型
  'identity.number': 'identityNumber', // 证件号码
  'bank.name': 'bankName', // 开户银行
  'bank.number': 'bankNumber', // 银行卡号
  'bank.holder': 'bankHolder', // 持卡人
};

// 金额保留原始小数位与前缀，不转成浮点数。
export function salaryText(amount: string) {
  const [integer = '', fraction] = amount.split('.');
  const grouped = integer.replaceAll(/\B(?=(\d{3})+(?!\d))/g, ',');
  return fraction === undefined ? grouped : `${grouped}.${fraction}`;
}

export interface Cell {
  item?: string; // 默认遮住的项目，用于点「查看」
  label: string; // 标题
  tail?: string; // 遮住后可以显示的后四位
  value: string; // 可直接显示的内容
}
const hidden = new Set(['bank.number', 'identity.number', 'salary']); // 默认遮住

// 有这一项就表示有权看而且有内容，不代表已经看到内容。
export function maskedItem(row: Pick<DailyRow, 'masked'>, key: string) {
  return row.masked?.[key];
}

// 明文与名称不同来源，只接收服务端允许的内容。
function cells(row: DailyRow, keys: string[], unset: string): Cell[] {
  return keys.flatMap((key) => {
    if (unavailable(row, key.split('.')[0])) return [];
    const label = labels[key] ?? key;
    // 遮住的三类只认单独的一组，混在原字段里的完整内容不显示。
    if (hidden.has(key)) {
      const tail = maskedItem(row, key);
      return tail === undefined ? [] : [{ label, value: '', item: key, tail }];
    }
    const value = screenValue(row, key, unset);
    return value ? [{ label, value }] : [];
  });
}

// 工号、用工与工资均按选中公司展示。
const companyFields = [
  'staffNo',
  'oldStaffNo',
  'status',
  'relation',
  'date',
  'payGroup',
  'probationEnd',
  'salary',
];

// 多家公司时个人信息和工资卡显示一次，任职与工资跟随页签。
export function detailGroups(row: DailyRow, unset: string) {
  if (Object.keys(row.companies ?? {}).length > 1) {
    return {
      basic: cells(row, [...person, ...card], unset),
      pay: [],
      job: cells(row, companyFields, unset),
    };
  }
  return {
    basic: cells(
      row,
      [...person, 'company', ...employment, 'oldStaffNo'],
      unset,
    ),
    pay: cells(row, ['salary', ...card], unset),
    job: [],
  };
}

// 正文规定转正只在试用期显示，日期不改变原状态。
export function isProbation(row: DailyRow) {
  return ['PROBATION', '试用期'].includes(row.fields?.status ?? '');
}

// 历史记录和离职工作只读，除此以外只读取后端操作清单。
export function writable(row: DailyRow, today: boolean) {
  return today && !['EXITED', '已离职'].includes(row.fields?.status ?? '');
}

// 多个异动动作合并成一个按钮，由办理页提供实际可选类型。
export function detailActions(row: DailyRow, today: boolean) {
  if (!writable(row, today)) return [];
  const allowed = row.actions ?? [];
  const moves = [
    'promote',
    'relation_change',
    'pay_change',
    'transfer',
    'secondment',
  ];
  const actions = [];
  if (allowed.includes('exit')) actions.push('exit' as const);
  if (moves.some((key) => allowed.includes(key))) actions.push('move' as const);
  if (isProbation(row) && allowed.includes('regularize'))
    actions.push('regularize' as const);
  return actions;
}

// 切换、关闭、失权立即释放原公司和画布，不缓存详情。
export function detailReader(close: () => void) {
  const row = shallowRef<DailyRow>();
  const session = dailySession();
  // 先销毁显示中的资料再发新请求。
  function clear() {
    session.clear();
    close();
    row.value = undefined;
  }
  // 同一时刻只接受最后一次读取。
  async function load(read: () => Promise<DailyRow>) {
    clear();
    const current = session.start();
    const next = await read();
    if (current()) row.value = next;
  }
  return { row, load, clear };
}

// 选中公司时只允许替换快照内的定位键。
export function selectCompany(query: DailyQuery, key: string) {
  return { ...query, key };
}

// 名单变动时禁止将相邻工作误作当前员工。
export function selectedDetail(
  query: DailyQuery,
  data: { items?: DailyRow[]; reset?: boolean; snapshot?: string },
) {
  const row = data.items?.[0];
  if (
    !query.key ||
    !query.snapshot ||
    data.reset ||
    data.snapshot !== query.snapshot ||
    data.items?.length !== 1 ||
    !row ||
    row.key !== query.key
  )
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  return row;
}

// 资料修改和档案合并都从花名册内打开，禁止传入资料原文。
export function profileTarget(row: DailyRow, kind: string) {
  return { name: rosterRoutes.profile, query: { kind, key: row.key } };
}

export type Post = Partial<NonNullable<DailyRow['posts']>[number]>;

// 岗位类型对应的词条，没收录的不猜。
const postKinds: Record<string, string> = {
  PRIMARY: 'primary', // 主岗
  PART: 'part',
  PART_TIME: 'part',
  SECONDARY: 'part', // 兼岗
  SUPPORT: 'support',
  SECONDMENT: 'support', // 临时支援
};
export function postKind(value?: string) {
  return postKinds[value ?? ''];
}

// 只在日期授权下展示起止日期。
export function postColumns(rows: Post[]) {
  const keys = ['kind', 'store', 'department', 'position', 'from', 'lastDay'];
  return keys.filter((key) =>
    rows.some((row) => {
      if (key === 'kind') return row.kind;
      if (key === 'from' || key === 'lastDay') return row.from;
      return row.fields?.[key] !== undefined;
    }),
  );
}

// 岗位历史沿用各自日期下的名称。
export function postValue(row: Post, key: string, unset: string) {
  return screenValue(row, key, unset);
}

// 只有当前公司日期可用且仍是试用期，才提示到期。
export function probationDue(row: DailyRow, day?: string) {
  const end = row.fields?.probationEnd;
  return Boolean(isProbation(row) && day && end && day >= end);
}

// 后端的姓名与证件两种申请共用修改入口。
export function profileActions(row: DailyRow, today: boolean) {
  if (!writable(row, today)) return [];
  const allowed = row.actions ?? [];
  const map: Record<string, string[]> = {
    note: ['note'], // 修改本任职备注
    phone: ['changePhone'], // 手机号
    identity: ['requestName', 'requestIdentity'], // 姓名或证件
    card: ['requestCard'], // 工资卡
    merge: ['MERGE'], // 重复档案
    undoMerge: ['SPLIT'], // 撤销合并
  };
  return Object.keys(map).filter((key) =>
    map[key]?.some((action) => allowed.includes(action)),
  );
}

// 卡证日期按账套业务日原样显示，不在前端推算保留时长。
export function documentStatus(row: DailyRow, group: 'bank' | 'identity') {
  const fields = row.fields ?? {};
  const cleared = fields[`${group}.clearedOn`];
  if (cleared) return { label: 'cleared', day: cleared };
  if (fields[`${group}.missing`] === 'true')
    return { label: group === 'bank' ? 'missingCard' : 'missingId' };
  const due = fields[`${group}.dueOn`];
  if (due) return { label: 'clearDate', day: due };
}

// 已清除或待补时不展示原文和照片。
function unavailable(row: DailyRow, group?: string) {
  if (group !== 'identity' && group !== 'bank') return false;
  const state = documentStatus(row, group);
  return Boolean(state && state.label !== 'clearDate');
}

// 证件和工资卡的原件类型。
const photoKinds = new Set([
  'BANK_CARD',
  'ID_BACK',
  'ID_BOTH',
  'ID_FRONT',
  'ID_INFO',
]);

// 仅允许详情返回的原件，读取和展示回执沿用相同名册条件与资产版本。
export function photoRequests(row: DailyRow, query: DailyQuery) {
  const daily = query as NonNullable<DailyRow['noteTarget']>;
  return (row.photoTargets ?? []).flatMap(
    ({ category, caseId, assetId, edition }) => {
      if (
        !category ||
        !photoKinds.has(category) ||
        !caseId ||
        !assetId ||
        !edition
      )
        return [];
      if (unavailable(row, category === 'BANK_CARD' ? 'bank' : 'identity'))
        return [];
      return [{ category, input: { daily, caseId, assetId, edition } }];
    },
  );
}
