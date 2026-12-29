// 工作台页签由同一份服务端授权统计决定。
import type { DeskResponse, Tab } from '../../../personnel/approval/desk';

// 新版明确返回权限，旧版仅非零的本人处置计数能证明入口可见。
export function tabsFor(tab: Tab, data: DeskResponse) {
  const { blocked = '0', pending = '0', canResolveBlocked } = data;
  if (tab !== 'pending' || !(canResolveBlocked ?? /^[1-9]\d*$/.test(blocked)))
    return [];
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
