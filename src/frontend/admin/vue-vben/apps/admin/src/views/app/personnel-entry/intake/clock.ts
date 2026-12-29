// 图 19、20。展示只到分钟，实际是否已过期仍用原始时刻判断。
import { deskTime } from '#/views/app/personnel/approval/desk';

// 账套时区无法取得时，明确标注统一时标，不用本机时区猜测。
export function batchTime(at?: string, zone?: string) {
  if (!at || !Number.isFinite(Date.parse(at))) return '—';
  return zone ? deskTime(at, zone) : `${deskTime(at, 'UTC')} UTC`;
}
