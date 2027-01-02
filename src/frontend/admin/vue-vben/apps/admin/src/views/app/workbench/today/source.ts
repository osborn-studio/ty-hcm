import type { Ticket } from '../../personnel/approval/desk';
// 今日的数据来源，全部是现有接口。后端没有下发对应页面的，那一块不读。
import type { ListKey, Row, TodayItem } from './rows';

import { fetchPersonnel } from '#/api';

import { deskPage, deskQuery, readDesk } from '../../personnel/approval/desk';
import { dailyRequest } from '../../personnel/roster-daily';
import { arrange, dayIn } from './order';
import { deskItems, listItems, merge } from './rows';

/** 一块内容：待办、入职、异动、离职、人员。 */
export type BlockKey = 'desk' | 'people' | ListKey;

/** 一块读到的东西。分类要等公司业务日，所以先留原始行。 */
export interface Found {
  blocked?: Ticket[]; // 卡住、由我处置的
  pending?: Ticket[]; // 我的待办
  people?: { active: number; pending: number }; // 在职和待入职人数
  rest: number; // 还有几件没读出来
  rows?: Row[]; // 清单行
  today?: string; // 后端给的业务日
  zone?: string; // 公司时区
}

/** 每块对应的现有页面，没有这个页面就是没有权限。 */
export const pageOf: Record<BlockKey, string> = {
  desk: 'PersonnelPending',
  entry: 'PersonnelEntry',
  exit: 'PersonnelExit',
  move: 'PersonnelMove',
  people: 'PersonnelRoster',
};

const SIZE = 100; // 后端允许的最大条数
const all = { page: 1, pageSize: SIZE }; // 第一页

/** 还没办完的页签，单据多到一页装不下时逐个读。 */
const openTabs: Record<ListKey, string[]> = {
  entry: ['待发起', '等员工', '等 HR 核验', '审批中', '待到岗'],
  exit: ['待提交', '审批中', '审批卡住', '待离职', '没办成'],
  move: ['待提交', '审批中', '审批卡住', '待生效', '没办成'],
};

/** 本人能读哪几块，只看后端下发了哪些页面。 */
export function todayKeys(has: (name: string) => boolean): BlockKey[] {
  const keys: BlockKey[] = ['desk', 'entry', 'move', 'exit', 'people'];
  return keys.filter((key) => has(pageOf[key]));
}

/** 读一个待办页签。接收确认只留四项资料，沿用待办页的办法。 */
async function readTab(tab: 'blocked' | 'pending') {
  const { approval } = fetchPersonnel();
  let zone: string | undefined;
  let blocked = 0; // 由我处置的卡住件数，没有资格时当作没有
  const list = await deskPage().read(
    () => readDesk(approval, deskQuery(tab, {}, all)),
    (data) => {
      zone = data.zone;
      blocked = data.canResolveBlocked ? Number(data.blocked ?? 0) : 0;
    },
  );
  const rest = Math.max(0, list.total - list.items.length);
  return { blocked, items: list.items, rest, zone };
}

/** 先读待办，真有卡住的单据要我处置时再读第二次。 */
async function readPending(): Promise<Found> {
  const pending = await readTab('pending');
  const stuck = pending.blocked > 0 ? await readTab('blocked') : undefined;
  return {
    blocked: stuck?.items,
    pending: pending.items,
    rest: pending.rest + (stuck?.rest ?? 0),
    zone: pending.zone,
  };
}

/** 三张清单各自的接口。 */
function listCall(key: ListKey) {
  const { entry, exit, move } = fetchPersonnel();
  return {
    entry: entry.ListPersonnelEntries,
    exit: exit.ListPersonnelExits,
    move: move.ListPersonnelMoves,
  }[key];
}

/** 一页装得下就读一次。装不下时按没办完的页签再读，办完的不占位置。 */
async function readList(key: ListKey): Promise<Found> {
  const call = listCall(key);
  const first = await call(all);
  const rows: Row[] = first.items ?? [];
  const today = rows.find((row) => row.businessDay)?.businessDay;
  if (Number(first.total ?? 0) <= rows.length) return { rest: 0, rows, today };
  // 件数是后端按同一权限数出来的。
  const count = (tab: string) => Number(first.counts?.[tab] ?? 0);
  const tabs = openTabs[key].filter((tab) => count(tab) > 0);
  const pages = await Promise.all(tabs.map((tab) => call({ ...all, tab })));
  const read = pages.flatMap((page) => page.items ?? []);
  const total = tabs.reduce((sum, tab) => sum + count(tab), 0);
  return {
    rest: Math.max(0, total - read.length),
    rows: [...read, ...rows],
    today,
  };
}

/** 人数只要总数，每次只取一行。 */
async function readPeople(): Promise<Found> {
  const { roster } = fetchPersonnel();
  const [active, pending] = await Promise.all(
    ['ACTIVE', 'PENDING'].map((tab) =>
      roster.ListDaily(dailyRequest({}, tab, { page: 1, size: 1 })),
    ),
  );
  return {
    people: {
      active: Number(active?.total ?? 0),
      pending: Number(pending?.total ?? 0),
    },
    rest: 0,
  };
}

/** 读一块。失败直接抛出，由页面决定怎么说。 */
export function readBlock(key: BlockKey): Promise<Found> {
  if (key === 'desk') return readPending();
  return key === 'people' ? readPeople() : readList(key);
}

/** 公司今天：先用后端给的业务日，没有再按公司时区算。 */
export function todayOf(found: Found[]) {
  return (
    found.find((block) => block.today)?.today ??
    dayIn(found.find((block) => block.zone)?.zone)
  );
}

/** 把读到的几块合成一份，同一张单只留待办里的那条。 */
export function itemsOf(found: Partial<Record<BlockKey, Found>>): TodayItem[] {
  const today = todayOf(Object.values(found));
  return merge([
    deskItems(found.desk?.pending),
    deskItems(found.desk?.blocked, true),
    listItems('entry', found.entry?.rows, today),
    listItems('move', found.move?.rows, today),
    listItems('exit', found.exit?.rows, today),
  ]);
}

/**
 * 等我处理的总数，外框或别的页面要显示时用。
 * 有一块没读到或没读完时 complete 为 false，这时不要把 count 当作全部。
 */
export async function readTodayCount(has: (name: string) => boolean) {
  const keys = todayKeys(has).filter((key) => key !== 'people');
  const found: Partial<Record<BlockKey, Found>> = {};
  const results = await Promise.allSettled(
    keys.map(async (key) => {
      found[key] = await readBlock(key);
    }),
  );
  return {
    complete:
      results.every((result) => result.status === 'fulfilled') &&
      Object.values(found).every((block) => block.rest === 0),
    count: arrange(itemsOf(found)).counts.mine,
  };
}
