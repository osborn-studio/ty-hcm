// 核实原工号按原登记和原申请续办。
import type { Old } from './rehire';

// 不能用退回、改过条件或其他人的申请发单。
export function approvedIssue(row: Old) {
  const issue = row.issue;
  if (row.state !== 'PASS' || !issue?.requestId || !issue.confirmed) return;
  if (issue.registration && row.registration !== issue.registration) return;
  return issue;
}

// 两个业务日期来自表单，按日历加一天，不读取浏览器当天。
export function formerPeriod(from: string, lastDay: string, start: string) {
  if (!from || !lastDay || !start || from > lastDay || lastDay >= start) return;
  const next = new Date(lastDay + 'T00:00:00Z');
  next.setUTCDate(next.getUTCDate() + 1);
  return { from, until: next.toISOString().slice(0, 10) };
}
