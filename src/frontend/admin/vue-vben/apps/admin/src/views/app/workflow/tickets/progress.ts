// 异动和离职清单共用：还有几件没办完，离最后一天还有几天。
const DAY = 86_400_000; // 一天的毫秒数
const SOON = 3; // 剩几天开始提醒，只影响颜色和文字

// 办完和取消的不算在办。
const open = new Set(['blocked', 'draft', 'failed', 'pending', 'ready']);

// 服务端没给数量时返回空，标题不写成 0 件。
export function unfinished(tabs: readonly { count?: string; name: string }[]) {
  const counted = tabs.filter((tab) => open.has(tab.name) && tab.count);
  if (counted.length === 0) return undefined;
  return counted.reduce((sum, tab) => sum + Number(tab.count), 0);
}

// 只按公司当天的日期比较，没有公司日期就不提醒。
export function dueOf(day?: string, today?: string) {
  if (!day || !today) return undefined;
  const count = Math.round((Date.parse(day) - Date.parse(today)) / DAY);
  if (Number.isNaN(count) || count > SOON) return undefined;
  if (count < 0) return { kind: 'bad', key: 'over', count: -count } as const;
  return { kind: 'warn', key: count ? 'soon' : 'today', count } as const;
}
