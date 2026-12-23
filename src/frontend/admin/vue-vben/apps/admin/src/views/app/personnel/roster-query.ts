import { validBusinessDay } from '../../../api/composables/personnel';
// 查询条件不包含姓名、工资组或账套标识。
import type { RosterQuery } from '../../../api/composables/personnel';

// 从原查询恢复界面，不携带旧快照。
export function restoreFilters(q: RosterQuery) {
  return {
    date: q.month ?? q.day ?? '', // 显式业务日或月
    period: q.month ? 'month' : 'day', // 查询期间粒度
    staffNo: q.staffNo ?? '', // 工号保留前导零
    view: q.view ?? 'ACTIVE', // 业务状态
    grain: q.grain ?? 'EMPLOYMENT', // 汇总口径
    size: q.size ?? 20, // 每页容量
  };
}

// 没有获权日历时等待用户选择。
export function initialFilters() {
  return restoreFilters({});
}

// 只验证日期组成，不进行时区换算。
function validDate(value: string, month: boolean) {
  return validBusinessDay(month ? `${value}-01` : value);
}

// 白名单序列化，条件变动统一回到第一页。
export function firstPage(
  form: ReturnType<typeof initialFilters>,
): RosterQuery {
  const { date, view, grain, size } = form;
  const month = form.period === 'month';
  if (
    !validDate(date, month) ||
    !Number.isInteger(size) ||
    size < 1 ||
    size > 100
  )
    throw new Error('PER_INVALID');
  // 空工号不传，避免后端按原文筛选空值。
  const staffNo = form.staffNo.trim();
  return {
    ...(month ? { month: date } : { day: date }),
    ...(staffNo ? { staffNo } : {}),
    view,
    grain,
    page: 1,
    size,
  };
}

// 仅同一快照允许翻页。
export function nextPage(q: RosterQuery, snapshot: string, page: number) {
  if (!snapshot.trim() || !Number.isSafeInteger(page) || page < 1)
    throw new Error('PER_INVALID');
  return { ...q, snapshot, page };
}
