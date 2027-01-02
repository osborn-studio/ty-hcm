// 工作台页签由同一份服务端授权统计决定。
import type { DeskResponse, Tab } from '../../../personnel/approval/desk';

import { deskTime } from '../../../personnel/approval/desk';

// 无权省略授权标记，不能用旧计数推断可见。
export function tabsFor(tab: Tab, data: DeskResponse) {
  const { blocked = '0', pending = '0', canResolveBlocked } = data;
  if (tab !== 'pending' || canResolveBlocked !== true) return [];
  return [
    { key: 'pending', count: pending },
    { key: 'blocked', count: blocked },
  ];
}

// 按实际经过的整天、小时或分钟显示，不推算当地业务日期。
export function duration(since?: string, now = Date.now()) {
  const minutes = Math.floor((now - Date.parse(since ?? '')) / 60_000);
  if (!Number.isFinite(minutes) || minutes < 0) return;
  if (minutes >= 1440) return ['days', Math.floor(minutes / 1440)] as const;
  if (minutes >= 60) return ['hours', Math.floor(minutes / 60)] as const;
  return ['minutes', minutes] as const;
}

// 链接不能指定任意人员或单据，必须命中服务端已授权的列表项。
function selection(
  tab: Tab,
  data: DeskResponse,
  link: { caseId?: unknown; tab?: unknown },
) {
  // 要看受阻单据却没有处置资格时，不拿普通待办里同号的顶替。
  const wanted = link.tab === 'blocked' ? 'blocked' : 'pending';
  if (tab !== wanted || typeof link.caseId !== 'string') return;
  return data.items?.find((item) => item.caseId === link.caseId);
}

// 入口参数只用于定位。先查普通待办，获得当前授权后再查询受阻单据。
export async function linkedDesk(
  current: Tab,
  link: { caseId?: unknown; tab?: unknown },
  read: (tab: Tab) => Promise<DeskResponse>,
) {
  let tab = current;
  let data = await read(tab);
  const requested = current === 'pending' && link.tab === 'blocked';
  if (requested && data.canResolveBlocked) {
    tab = 'blocked';
    data = await read(tab);
  }
  // 处置资格收回时只返回普通待办。
  if (tab === 'blocked' && !data.canResolveBlocked) {
    tab = 'pending';
    data = await read(tab);
  }
  return { ...data, tab, selected: selection(tab, data, link) };
}

const LARGEST = 100; // 服务器一页最多给这么多

// 按页找完本人的全部待办。找不到就返回空，不问是什么原因。
export async function findPending(
  caseId: string,
  read: (
    paging: { page: number; pageSize: number },
    snapshot?: string,
  ) => Promise<DeskResponse>,
) {
  let seen = 0;
  let snapshot: string | undefined; // 后面几页沿用第一页的快照
  for (let page = 1; ; page++) {
    const data = await read({ page, pageSize: LARGEST }, snapshot);
    const items = data.items ?? [];
    const found = items.find((item) => item.caseId === caseId);
    if (found) return found;
    // 查完了，或服务器没有更多内容。
    seen += items.length;
    if (items.length === 0 || seen >= Number(data.total ?? 0)) return;
    snapshot = data.snapshot;
  }
}

// 待办网址带了单据编号。先看当前页，没有再找其余的，都没有就说明。
export async function linkedCase(
  data: DeskResponse,
  caseId: string | undefined,
  read: Parameters<typeof findPending>[1],
): Promise<DeskResponse> {
  if (!caseId) return data;
  const here = data.items?.find((item) => item.caseId === caseId);
  const selected = here ?? (await findPending(caseId, read));
  return { ...data, missing: !selected, selected };
}

// 公用标签已有的办理动作沿用原词典。受阻专属事件在记录正文补齐。
const events: Record<string, string> = {
  SUSPEND: 'action.SUSPEND', // 原步骤暂停
  EXCEPTION_RETURN: 'action.EXCEPTION_RETURN', // 例外退回
  BLOCK: 'history.blocked', // 原执行受阻
  DISPATCH: 'history.sent', // 已发起执行
  CHECK: 'lookup', // 回查
  RESTORE: 'action.RESTORE', // 恢复办理
  RESCHEDULE: 'history.reschedule', // 入职改期
  RESTORE_EXIT: 'history.restore', // 恢复在职
  CANCEL_EXIT: 'history.cancel', // 取消离职
  RESCHEDULE_EXIT: 'history.exitDate', // 离职改期
};

// 记录只取当前获准的人、时间、动作和意见。
export function historyRow(
  row: { action?: string; actor?: string; at?: string; opinion?: string },
  zone: string,
  text: (key: string) => string,
) {
  const key = events[row.action ?? ''];
  const note = key ? text(key) : '';
  return {
    at: deskTime(row.at, zone), // 公司当地时间
    actor: row.actor, // 实际办理人
    action: key ? undefined : row.action, // 公用动作标签
    opinion: [note, row.opinion].filter(Boolean).join(' · '), // 专项动作及意见
  };
}
