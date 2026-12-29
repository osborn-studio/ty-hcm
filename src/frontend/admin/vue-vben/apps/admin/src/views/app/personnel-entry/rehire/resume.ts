// 核实原工号按原登记和原申请续办。
import type { Issue, Old } from './rehire';

type Original = NonNullable<Old['issue']>;

// 原单回包只包含填写过的用工条件，未填项继续省略。
function originalTerms(terms: Original['terms']): Issue['terms'] {
  if (!terms) return;
  return {
    company: terms.company,
    store: terms.store,
    position: terms.position,
    start: terms.start,
    employment: terms.employment,
    probationEnd: terms.probationEnd,
    noProbation: terms.noProbation,
    supervisor: terms.supervisor,
    seat: terms.seat,
    exemptReason: terms.exemptReason,
    payGroup: terms.payGroup,
    amount: terms.amount,
  };
}

// 经办续办使用原请求号及原文，不从当前表单补字段或生成新号。
export function originalRequest(issue: Original): Issue {
  return {
    requestId: issue.requestId,
    registration: issue.registration,
    rehireEmploymentNo: issue.rehireEmploymentNo,
    confirmed: issue.confirmed,
    draft: undefined,
    name: issue.name,
    login: issue.login,
    mode: issue.mode,
    proxyKind: issue.proxyKind,
    proxyDetail: issue.proxyDetail,
    terms: originalTerms(issue.terms),
  };
}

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
  const next = new Date(`${lastDay}T00:00:00Z`);
  next.setUTCDate(next.getUTCDate() + 1);
  return { from, until: next.toISOString().slice(0, 10) };
}
