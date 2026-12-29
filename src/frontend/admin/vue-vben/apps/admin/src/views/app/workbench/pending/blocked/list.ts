// 工作台页签由同一份服务端授权统计决定。
import type { DeskResponse, Tab } from '../../../personnel/approval/desk';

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
function selection(tab: Tab, data: DeskResponse, caseId: unknown) {
  return tab === 'blocked' && typeof caseId === 'string'
    ? data.items?.find((item) => item.caseId === caseId)
    : undefined;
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
  return { ...data, tab, selected: selection(tab, data, link.caseId) };
}
