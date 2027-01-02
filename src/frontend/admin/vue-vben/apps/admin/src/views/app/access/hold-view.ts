// 待核申请只存编号，名称从现有的名册、角色范围和授权面板读取。读不到时按缺名处理，不用编号代替。
import type { SelectedEpoch } from './epoch';

import type {
  AccessPanel,
  DirectChange,
} from '#/api/composables/enterprise-access';
import type {
  AllocationInput,
  AllocationView,
  GrantHold,
  GrantHoldJob,
} from '#/api/composables/grant-holds';

import { listDirectory } from '#/api/composables/directory';
import { enterpriseAccess } from '#/api/composables/enterprise-access';
import { readHcmAllocations } from '#/api/composables/hcm-allocations';

import { ambiguousObjectIds } from '../permission/role/scope-label';
import { validTimeZone } from '../permission/role/scope-time';
import { directTarget, validPanel } from './direct';

/** 一个事项和申请中选定的对象，缺名时对应位置为空。 */
export interface HoldLine {
  dateFrom?: string; // 业务首日
  dateTo?: string; // 业务末日，含当天
  item?: string; // 事项名称
  objects: (string | undefined)[]; // 门店等对象名称
}

/** 可以作为依据的一份工作。 */
export interface HoldWork {
  id: string; // 只用于提交，不显示
  name: string; // 公司名称，可能为空
  same: boolean; // 与另一份工作同名，无法区分
}

/** 申请双方和范围，名称齐备才允许核准。 */
export interface HoldView {
  complete: boolean; // 全部名称和时刻可以核对
  createdAt?: string; // 申请时刻
  from?: string; // 预约生效时刻，空值为核准后立即生效
  id: string; // 只用于提交，不显示
  initiator?: string; // 申请人
  initiatorId?: number; // 判断是否本人提交
  jobs: HoldWork[]; // 可以选作依据的工作
  lines: HoldLine[]; // 事项与对象
  lone: boolean; // 暂时无人可以核准
  reason?: string; // 申请原因
  replaces: boolean; // 核准后替换原有范围
  role?: string; // 角色名称，个人授权没有角色
  scoped: boolean; // 角色范围申请
  until?: string; // 截止时刻
  user?: string; // 受让人
  userId?: number; // 受让账号
  zone?: string; // 账套时区
}

/** 一次打开清单时读到的名称来源，全部属于同一账套。 */
interface HoldSources {
  panels: Map<number, AccessPanel>; // 个人授权的核准目录
  people: Map<number, string>; // 名册
  scopes: Map<string, AllocationView>; // 角色范围目录
}

// 同一个人同一角色只读取一次。
function scopeKey(hold: GrantHold) {
  return JSON.stringify([hold.scope?.roleId, hold.userId]);
}

// 单项读取失败只影响用到它的申请，不让整份清单失败。
async function attempt(read: () => Promise<void>) {
  try {
    await read();
  } catch {
    console.error('[待核授权] 名称读取失败');
  }
}

// 申请较多时最多同时发出四个请求。
async function eachFour(tasks: (() => Promise<void>)[]) {
  const queue = [...tasks];
  const worker = async () => {
    for (let task = queue.shift(); task; task = queue.shift())
      await attempt(task);
  };
  await Promise.all([worker(), worker(), worker(), worker()]);
}

// 姓名后附登录名，便于区分同名的人。
async function readPeople(people: HoldSources['people']) {
  const list = await listDirectory('user', { all: true });
  for (const row of list.items ?? []) {
    const label = [row.realname, row.username].filter(Boolean).join(' · ');
    if (row.id && label) people.set(row.id, label);
  }
}

// 角色范围申请按角色和受让人读取，其他账套或其他对象的答复不采用。
async function readScope(hold: GrantHold, book: string, out: HoldSources) {
  const roleId = hold.scope?.roleId;
  const view = await readHcmAllocations({ roleId, userId: hold.userId });
  if (
    view.roleId === roleId &&
    view.userId === hold.userId &&
    view.context?.bookId === book
  )
    out.scopes.set(scopeKey(hold), view);
}

// 个人授权申请沿用权限详情的核准目录和核对规则。
async function readPanel(userId: number, book: string, out: HoldSources) {
  const panel = await enterpriseAccess.ReadAccess({ userId });
  if (panel.bookId === book && validPanel(panel, userId))
    out.panels.set(userId, panel);
}

/** 按申请去重后读取名称，单项失败不影响其他申请。 */
export async function readHoldSources(
  holds: GrantHold[],
  epoch: SelectedEpoch,
) {
  const out: HoldSources = {
    panels: new Map(),
    people: new Map(),
    scopes: new Map(),
  };
  if (holds.length === 0) return out;
  const book = epoch.book ?? '';
  const scoped = new Map(
    holds.filter((v) => v.scope).map((v) => [scopeKey(v), v]),
  );
  const users = new Set(
    holds.filter((v) => v.direct && v.userId).map((v) => Number(v.userId)),
  );
  await eachFour([
    () => readPeople(out.people),
    ...[...scoped.values()].map((v) => () => readScope(v, book, out)),
    ...[...users].map((id) => () => readPanel(id, book, out)),
  ]);
  return out;
}

// 对象名称后附工资组。缺名或重名无法区分时为空。
function objectNames(
  ids: string[],
  item?: NonNullable<AllocationView['items']>[number],
) {
  const { limit = [], objects = [], selected = [] } = item ?? {};
  // 只在可选、已选和本次申请的对象之间判断重名。
  const known = new Set([...ids, ...limit, ...selected]);
  const named = objects.filter((v) => v.id && known.has(v.id));
  const ambiguous = ambiguousObjectIds(named);
  return ids.map((id) => {
    const found = named.filter((v) => v.id === id);
    const name = found.length === 1 ? found[0]?.name?.trim() : '';
    return name && !ambiguous.has(id)
      ? [name, found[0]?.group].filter(Boolean).join(' · ')
      : undefined;
  });
}

// 角色范围逐个事项列出，事项在目录中必须唯一。
function scopeLines(input: AllocationInput, view?: AllocationView): HoldLine[] {
  return (input.choices ?? []).map((choice) => {
    const items = (view?.items ?? []).filter((v) => v.id === choice.itemId);
    const item = items.length === 1 ? items[0] : undefined;
    return {
      dateFrom: choice.dateFrom,
      dateTo: choice.dateTo,
      item: item?.name?.trim() || undefined,
      objects: objectNames(choice.objectIds ?? [], item),
    };
  });
}

// 角色范围申请的角色、事项和对象。
function scopeDetail(input: AllocationInput, view?: AllocationView) {
  const role = view?.roleName?.trim() || undefined;
  return {
    expected: input.action === 'ASSIGN' && !!role,
    from: input.from,
    lines: scopeLines(input, view),
    reason: input.reason,
    replaces: !!view?.assigned,
    role,
    until: input.until,
    zone: view?.context?.timeZone,
  };
}

// 个人授权只有一个事项和一个对象，沿用权限详情的同名判断。
function directLine(input?: DirectChange, panel?: AccessPanel): HoldLine {
  const target = panel && input ? directTarget(panel, input) : undefined;
  const name = [target?.objectName, target?.group].filter(Boolean).join(' · ');
  return {
    dateFrom: input?.dateFrom,
    dateTo: input?.dateTo,
    item: target?.itemName,
    objects: [name || undefined],
  };
}

// 个人授权没有角色，也不替换其他授权。
function directDetail(input?: DirectChange, panel?: AccessPanel) {
  return {
    expected: input?.action === 'GRANT',
    from: input?.from,
    lines: [directLine(input, panel)],
    reason: input?.reason,
    replaces: false,
    role: undefined,
    until: input?.until,
    zone: panel?.timeZone,
  };
}

// 公司没有名称，或与另一份工作同名时，不能选作依据。
function works(jobs: GrantHoldJob[]): HoldWork[] {
  const names = jobs.map((job) => job.company?.trim() ?? '');
  return jobs.flatMap((job, n) => {
    const name = names[n] ?? '';
    const same = !!name && names.filter((v) => v === name).length > 1;
    return job.id ? [{ id: job.id, name, same }] : [];
  });
}

// 两类申请只有一类有内容，各用自己的名称来源。
function detailOf(hold: GrantHold, sources: HoldSources) {
  return hold.scope
    ? scopeDetail(hold.scope, sources.scopes.get(scopeKey(hold)))
    : directDetail(hold.direct, sources.panels.get(hold.userId ?? 0));
}

/** 把一份申请换成可以核对的内容，任何一项缺名都标记为不完整。 */
export function describeHold(hold: GrantHold, sources: HoldSources): HoldView {
  const { expected, ...detail } = detailOf(hold, sources);
  const user = sources.people.get(hold.userId ?? 0);
  const initiator = sources.people.get(hold.initiator ?? 0);
  // 事项、对象、双方和截止时刻都能核对才算完整。
  const named =
    !!user &&
    !!initiator &&
    detail.lines.every((line) => line.item && line.objects.every(Boolean));
  const timed = !!detail.until && validTimeZone(detail.zone);
  return {
    ...detail,
    complete: expected && named && timed,
    createdAt: hold.createdAt,
    id: hold.id ?? '',
    initiator,
    initiatorId: hold.initiator,
    jobs: works(hold.jobs ?? []),
    lone: !!hold.lone,
    scoped: !!hold.scope,
    user,
    userId: hold.userId,
  };
}

/** 列出当前登录人不能核准的全部原因，空列表表示可以核准。服务端仍会逐次复核。 */
export function holdBlocks(row: HoldView, actor: number) {
  const checks: [boolean, string][] = [
    [row.lone, 'lone'],
    [!(actor > 0), 'actorUnknown'],
    [row.initiatorId === actor, 'selfInitiator'],
    [row.userId === actor, 'selfRecipient'],
    [!row.complete, 'nameless'],
  ];
  return checks.filter(([blocked]) => blocked).map(([, reason]) => reason);
}
