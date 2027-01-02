// 日名册只使用服务端已筛选、去重的代表工作。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import { personnelFailure } from '#/api/composables/personnel';

import { rosterTarget } from './roster-routes';

type List = PersonnelGroups['roster']['ListDaily'];
export type DailyQuery = Parameters<List>[0];
export type DailyResult = Partial<PersonnelResult<List>>;
export type DailyRow = Partial<NonNullable<DailyResult['items']>[number]>;
export type DailyForm = Record<string, unknown>;
/** 后端给出的办理动作，以及只能查看时的名册范围。 */
export interface RosterAccess {
  items?: { action?: string; until?: string }[]; // 可办动作和截止时刻
  rosterEntries?: { until?: string }[]; // 只能查看的人可看的门店
}

// 页签决定顺序，实际字段由本页授权投影决定。
export const dailyTabs = ['ACTIVE', 'PENDING', 'EXITED', 'ALL'];
export const dailyFilters = [
  'company',
  'store',
  'department',
  'position',
  'status',
];
export const baseColumns = [
  'name',
  'staffNo',
  'company',
  'department',
  'store',
  'position',
  'relation',
  'status',
  'date',
  'payGroup',
];
const columnOrder: Record<string, string[]> = {
  ACTIVE: baseColumns, // 在职
  PENDING: [
    'name',
    'company',
    'store',
    'position',
    'relation',
    'date',
    'progress',
  ], // 待入职
  EXITED: [
    'name',
    'staffNo',
    'company',
    'store',
    'position',
    'relation',
    'date',
    'lastDay',
    'exitReason',
  ], // 已离职
  ALL: [...baseColumns, 'progress'], // 同人只列一行
};

// 只传本页允许的筛选字段和非空选项。
function submittedFilters(form: DailyForm) {
  const filters: Record<string, string> = {};
  for (const field of dailyFilters) {
    const value = form[field];
    if (typeof value === 'string' && value) filters[field] = value;
  }
  return filters;
}

// 姓名和工号完整匹配，空日期交由后台按公司今天处理。
export function dailyRequest(
  form: DailyForm,
  tab: string,
  paging: Pick<DailyQuery, 'page' | 'size'>,
  snapshot?: string,
): DailyQuery {
  const search = String(form.search ?? '').trim();
  // 协议会省略空映射，首次查询和重置时保持正文一致。
  const filters = submittedFilters(form);
  return {
    tab,
    ...(Object.keys(filters).length > 0 ? { filters } : {}),
    ...paging,
    ...(search && { search }),
    ...(form.day && typeof form.day === 'string' ? { day: form.day } : {}),
    ...(snapshot && { snapshot }),
  };
}

// 服务端可能以新首页代替旧页，禁止把它显示成旧页码。
export function dailyPage(reply: DailyResult, snapshot?: string) {
  if (
    reply.reset ||
    !reply.snapshot ||
    (snapshot && snapshot !== reply.snapshot)
  )
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  return { items: reply.items ?? [], total: reply.total ?? 0 };
}

// 动态生成列，列设置与表头共用同一集合。
export function dailyColumns(tab: string, rows: DailyRow[]) {
  return (columnOrder[tab] ?? []).filter((field) =>
    rows.some((row) =>
      field === 'progress'
        ? Boolean(row.progress)
        : row.fields?.[field] !== undefined,
    ),
  );
}

// 业务名称缺失时不回退到编号。
export function screenValue(row: DailyRow, field: string, unset: string) {
  const value = row.fields?.[field];
  if (value === undefined) return '';
  if (
    [
      'company',
      'department',
      'payGroup',
      'position',
      'relation',
      'store',
    ].includes(field)
  )
    return row.names?.[field] || unset;
  return value;
}

// 在全部页签也按后端返回的代表工作类型处理。
export function rowActions(row: DailyRow, tab: string, canRehire: boolean) {
  if (tab === 'PENDING' || row.progress) return ['view'];
  const exited =
    row.actions?.includes('REHIRE') ||
    tab === 'EXITED' ||
    ['EXITED', '已离职'].includes(row.fields?.status ?? '');
  return exited && canRehire && !row.reentering
    ? ['detail', 'rehire']
    : ['detail'];
}

// 待入职只带入职单号，重新入职只带日名册键。
export function entryTarget(row: DailyRow, action: string) {
  if (action === 'rehire') return rosterTarget('rehire', row.key);
  return {
    path: '/app/personnel/entry',
    query: { caseId: row.caseId },
  };
}

// 名册的进度与办理进度词典对应，不把未知值显示给用户。
const progress: Record<string, string> = {
  APPROVING: 'PENDING', // 审批中
  APPROVAL_BLOCKED: 'BLOCKED', // 审批受阻
  PENDING_ARRIVAL: 'ARRIVAL', // 等待到岗
  BLOCKED: 'ARRIVAL_LOCKED', // 实际日期受阻
  STAFF_CHECK: 'staffCheck', // 工号待核
  RESCHEDULING: 'DATE_PENDING', // 改期办理中
  RESCHEDULE_BLOCKED: 'rescheduleBlocked', // 改期受阻
  FAILED: 'FAILED', // 办理失败
  RESULT_UNKNOWN: 'CHECKING', // 正在核对结果
};

// 未知进度走通用未设置文案。
export function progressKey(value: string) {
  return progress[value] ?? '';
}

// 只有能定位的获权行才展示办理入口。
export function visibleActions(row: DailyRow, tab: string) {
  const actions = row.actions ?? [];
  if (actions.includes('VIEW_ENTRY') && row.caseId) return ['view'];
  if (!row.key) return [];
  return rowActions(row, tab, actions.includes('REHIRE')).filter(
    (action) =>
      action === 'rehire' ||
      (action === 'detail' && actions.includes('DETAIL')),
  );
}

// 当前页签有获权的筛选项才创建选项，以原编号回传。
export function dailyOptions(data: DailyResult, unset: string) {
  const options: Record<string, { label: string; value: string }[]> = {};
  for (const key of dailyFilters) {
    const available = data.filters?.[key]?.options;
    if (available)
      options[key] = Object.entries(available).map(([value, label]) => ({
        value,
        label: label || unset,
      }));
  }
  return options;
}

// 绑定服务端实际业务日，跨午夜翻页不转到另一份名单。
export function dayQuery(request: DailyQuery, data: DailyResult) {
  return { ...request, day: data.day ?? request.day, snapshot: data.snapshot };
}

// 用查询代次隔离不同页签和登录，关闭时令所有回调失效。
export function dailySession() {
  let generation = 0;
  return {
    // 只允许最新一次读取写回。
    start() {
      const sent = ++generation;
      return () => sent === generation;
    },
    // 清除在途读取依据。
    clear() {
      generation++;
    },
  };
}

// Vxe 每次代理返回都会更新视图，让迟到的旧请求跟随最新查询。
export function latestList<T>() {
  let latest: Promise<T>;
  return (read: () => Promise<T>) => {
    const pending = read();
    const result: Promise<T> = pending.then((value) =>
      latest === result ? value : latest,
    );
    latest = result;
    return result;
  };
}

// 按服务端下发的最早截止时刻清场，跨越浏览器计时上限时重新计时。
export function rosterExpiry(clear: () => void) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const stop = () => clearTimeout(timer);
  // 长时间授权按最大安全延迟分段等待。
  function wait(until: number) {
    const left = until - Date.now();
    if (left <= 0) return clear();
    timer = setTimeout(() => wait(until), Math.min(left, 2_147_483_647));
  }
  // 每次读取都替换旧的授权截止时间。
  function arm(rows: { until?: string }[]) {
    stop();
    const ends = rows
      .map((item) => Date.parse(item.until ?? ''))
      .filter((end) => Number.isFinite(end));
    if (ends.length > 0) wait(Math.min(...ends));
  }
  return { arm, stop };
}

// 能不能看名册由名册接口决定。只有查看权的人没有办理能力，查询被拒时只收起按钮。
export async function rosterCapabilities(
  read: () => Promise<RosterAccess>,
): Promise<RosterAccess> {
  try {
    return await read();
  } catch (error) {
    if (personnelFailure(error) === 403) return {};
    throw error;
  }
}
