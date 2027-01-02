// 资料核实与实到分开记载，只核实当前仍待处理的那一条。
import type { Fact } from './arrival';
import type { Flow } from './workflow';

import { computed, ref } from 'vue';

import { t } from './display';
import { invalid } from './guard';
import { factCommand, factTarget, reporting } from './workflow';

// 一把锁涉及的日期，止日不含当天，没有止日就是一直锁着。
export type LockSpan = { from: string; until?: string };

// 只认真实存在的日期，其余内容一律不显示。
function isDay(value: unknown): value is string {
  return (
    typeof value === 'string' &&
    /^\d{4}-\d{2}-\d{2}$/.test(value) &&
    !Number.isNaN(Date.parse(value))
  );
}

// 只取每把锁的起止日期，同一段只留一次。没有锁或读不懂时不编日期。
export function lockSpans(raw?: string): LockSpan[] {
  if (!raw) return [];
  try {
    const locks: LockSpan[] = JSON.parse(raw)?.locks ?? [];
    const spans = locks
      .filter((lock) => isDay(lock?.from) && (!lock.until || isDay(lock.until)))
      .map(({ from, until }) => ({ from, until }));
    return [...new Map(spans.map((s) => [`${s.from}:${s.until}`, s])).values()];
  } catch {
    console.warn('[人事] 锁期日期无法读取');
    return [];
  }
}

// 只锁一天写当天，没有止日写从哪天起，其余写起止。
export function lockText({ from, until }: LockSpan) {
  if (!until) return t('lockFrom', { from });
  const next = new Date(Date.parse(from) + 86_400_000).toISOString();
  return next.startsWith(until)
    ? t('lockDay', { from })
    : t('lockSpan', { from, until });
}

// “属实”指原异议属实，不能理解成资料无误。
export function needsCorrection(facts: Fact[]) {
  return facts.some(
    (item) =>
      item.kind === 'VERIFY' &&
      item.priorId &&
      facts.some(
        (prior) =>
          prior.id === item.priorId &&
          ['MISMATCH', 'OBJECTION'].includes(prior.kind ?? ''),
      ),
  );
}

// 只有本次业务授权包含的动作才可展示。
function granted(flow: Flow, action: string) {
  return !!flow.detail.value.actions?.includes(action);
}

// 员工来过先记报到，不匹配不能签发亲验通过。
function mismatch(flow: Flow) {
  const report = reporting(flow);
  const save = factCommand(
    flow,
    flow.api.arrival.RecordPersonnelArrivalObjection,
  );
  return (reason: string) =>
    flow.guard.run(async () => {
      if (!flow.options.value.mismatch || !reason.trim()) invalid();
      if (!flow.detail.value.actualDay && granted(flow, 'REPORT'))
        await report();
      if (!flow.options.value.mismatch) invalid(409);
      const issue = { kind: 'MISMATCH', reason: reason.trim() };
      await save({ ...factTarget(flow), ...issue });
      flow.form.matched = false;
      await flow.refresh();
    });
}

// 只录消息所指日，不代填实际日期。
function message(flow: Flow) {
  const save = factCommand(
    flow,
    flow.api.arrival.RecordPersonnelArrivalMessage,
  );
  return (reportedDay: string, source: string) =>
    flow.guard.run(async () => {
      const sourceRef = source.trim();
      if (!granted(flow, 'MESSAGE') || !sourceRef || !reportedDay) invalid();
      await save({ ...factTarget(flow), sourceRef, reportedDay });
      await flow.refresh();
    });
}

// 经办失效时先接手，核实结论必须指向获准的原记录。
function resolve(flow: Flow, pending: () => Fact[]) {
  const save = factCommand(flow, flow.api.arrival.VerifyPersonnelArrival);
  return (fact: Fact, result: 'INVALID' | 'VERIFY', reason: string) =>
    flow.guard.run(async () => {
      if (
        !reason.trim() ||
        !fact.id ||
        !pending().some((item) => item.id === fact.id)
      )
        invalid();
      await save({
        ...factTarget(flow),
        arrivalId: fact.id,
        result,
        reason: reason.trim(),
      });
      await flow.refresh();
    });
}

// 接手完成前禁止处理原经办的消息。
function pendingFacts(flow: Flow) {
  const detail = flow.detail.value;
  if (!granted(flow, 'VERIFY_DATE') || detail.takeoverRequired) return [];
  return detail.facts?.filter((item) => item.id && item.pending) ?? [];
}

// 经办提示只含变动时刻，说明从有权回读的事实中取。
export function useIssues(flow: Flow) {
  const changed = ref<string[]>([]);
  const pending = computed(() => pendingFacts(flow));
  return {
    changed,
    pending, // 提示时间与当前待核
    message: message(flow),
    mismatch: mismatch(flow),
    resolve: resolve(flow, () => pending.value),
    notices: () =>
      flow.guard.run(async () => {
        if (!granted(flow, 'NOTICES')) return;
        const result = await flow.api.arrival.ArrivalNotices({
          caseId: flow.row.caseId,
        });
        changed.value = result.changedAt ?? [];
      }),
  };
}
