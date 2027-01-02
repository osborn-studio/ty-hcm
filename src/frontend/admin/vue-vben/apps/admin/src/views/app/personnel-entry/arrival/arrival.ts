// 图18 查验窗口、允许展示的身份资料及一次性查看。
import type { EntryRow } from '../list';

import type { PersonnelGroups, PersonnelResult } from '#/api';
import type { Entry } from '#/views/app/personnel/approval/desk';

type Detail = PersonnelResult<
  PersonnelGroups['arrival']['ReadPersonnelArrival']
>;
export type Fact = {
  actorName?: string; // 受权查验人姓名
  pending?: boolean; // 尚需经办核实
  priorId?: string; // 被核实的原记录
  requestId?: string; // 仅本人的办理请求
} & Partial<NonNullable<Detail['facts']>[number]>;
export type Arrival = {
  actions?: string[]; // 本次获准办理的事项
  businessDay?: string; // 账套当地业务日
  facts?: Fact[]; // 到店和核实记录
  takeoverRequired?: boolean; // 原经办已经失效
  zone?: string; // 公司时区
} & Omit<Partial<Detail>, 'facts'>;
export interface Visit {
  day: string; // 实际日期
  matched: boolean; // 当场亲验无误
  today?: string; // 公司业务日
}

// 仅取证件原件及线稿中的八项，排除代录原因和内部核验意见。
export function identity(view: Entry) {
  const categories = new Set(['ID_BACK', 'ID_BOTH', 'ID_FRONT', 'ID_INFO']);
  const { values, names, arrangement } = view;
  return {
    name: values?.name, // 本人
    phone: values?.phone, // 联系电话
    kind: values?.['identity.kind'], // 证件类型
    number: values?.['identity.number'], // 原样展示的号码
    post: [names?.store, names?.position].filter(Boolean).join(' · '), // 门店岗位
    day: arrangement?.date, // 已批日期
    relation: names?.relation, // 用工类型
    mode: view.mode, // 填写方式
    photos:
      view.originals?.filter(
        ({ assetId, edition, category }) =>
          assetId && edition && categories.has(category ?? ''),
      ) ?? [], // 当前版本证件照
  };
}

// 待到岗离开后立即作废回调，包括已开始读取的照片。
export function photoAccess<T>(
  valid: () => boolean,
  load: () => Promise<T>,
  ack: (key: string) => Promise<unknown>,
  track: <R>(task: () => Promise<R>) => Promise<R> = (task) => task(),
) {
  // 查看与展示均在异步前后核实当前窗口。
  async function guarded<R>(task: () => Promise<R>) {
    if (!valid()) throw new DOMException('查验已结束', 'AbortError');
    const value = await track(task);
    if (!valid()) throw new DOMException('查验已结束', 'AbortError');
    return value;
  }
  return {
    read: () => guarded(load),
    shown: (key: string) => guarded(() => ack(key)),
  };
}

// 已有报到日与未核消息冲突时不能按计划确认。
export function conflicting(detail: Arrival) {
  return detail.facts?.some(
    (fact) =>
      fact.kind === 'MESSAGE' &&
      fact.pending &&
      !!detail.actualDay &&
      fact.reportedDay !== detail.actualDay,
  );
}

// 核实属实的错误必须终止重填，不能用再次勾选代替本人认可。
export function unresolved(detail: Arrival) {
  const facts = detail.facts ?? [];
  return facts.some((fact) => {
    if (fact.kind !== 'MISMATCH' && fact.kind !== 'OBJECTION') return false;
    return !facts.some(
      (next) =>
        next.priorId && next.priorId === fact.id && next.kind === 'INVALID',
    );
  });
}

// 有消息未核、报到、亲验或已核实来过都不能按没来办理。
export function visited(detail: Arrival) {
  if (
    detail.actualDay ||
    ['INSPECTED', 'REPORTED'].includes(detail.state ?? '')
  )
    return true;
  const facts = detail.facts ?? [];
  if (detail.state === 'MESSAGE' && facts.length === 0) return true;
  return facts.some((fact) => {
    if (fact.kind === 'REPORT' || fact.kind === 'INSPECT') return true;
    return (
      fact.kind === 'MESSAGE' &&
      !facts.some(
        (next) =>
          next.priorId && next.priorId === fact.id && next.kind === 'INVALID',
      )
    );
  });
}

// 本人最近一次亲验仍有效时沿用。后端对同一次报到不收第二次签署，作废后才可重验。
export function signedVisit(detail: Arrival) {
  const visit = detail.facts?.filter((fact) => fact.kind === 'INSPECT').at(-1);
  return (
    detail.state === 'INSPECTED' &&
    detail.checkState !== 'INVALID' &&
    !!visit?.requestId
  );
}

// 代录只能使用本人认可或已完成当面核对的结果。
export function acknowledged(view: Entry) {
  if (view.confirmation === '本人说有误') return false;
  return (
    view.mode === 'SELF' ||
    ['已当面核对', '本人已确认'].includes(view.confirmation ?? '')
  );
}

// 仅允许已结束的改期或原计划进入到岗查验，在审、受阻仍不可看原件。
export function arrivalStage(stage?: string) {
  return [
    'ARRIVAL',
    'ARRIVAL_PLAN',
    'DATE_APPROVED',
    'DATE_RETURNED',
    'DATE_STOPPED',
    'DATE_WITHDRAWN',
  ].includes(stage ?? '');
}

// 原动作和原单状态共同决定是否还在查验窗口。
export function inspectable(row: EntryRow, detail: Arrival) {
  return (
    detail.executionState === 'READY' &&
    row.progress?.startsWith('待到岗') === true &&
    (detail.actions ?? row.actions)?.some((key) =>
      ['ACTUAL_DATE', 'ARRIVED', 'MISMATCH'].includes(key),
    ) === true
  );
}

// 当地业务日期和原报到日都不能由计划日代替。
function verified(view: Entry, detail: Arrival, visit: Visit) {
  if (!visit.day || !visit.matched || !acknowledged(view)) return false;
  if (visit.today && visit.day > visit.today) return false;
  if (detail.actualDay && detail.actualDay !== visit.day) return false;
  return !unresolved(detail) && !conflicting(detail);
}

// 当前详情优先于列表动作。
function available(row: EntryRow, view: Entry, detail: Arrival) {
  const allowed = (key: string) =>
    !!(detail.actions ?? row.actions)?.includes(key);
  const inspect = arrivalStage(view.stage) && inspectable(row, detail);
  const confirm = inspect && (allowed('ACTUAL_DATE') || allowed('ARRIVED'));
  return {
    inspect,
    confirm, // 亲验窗口与正式办理
    actual: confirm || (inspect && allowed('REPORT')), // 现场日期
    mismatch: inspect && allowed('MISMATCH'), // 提出差异
    absent:
      allowed('NO_SHOW') &&
      detail.executionState === 'READY' &&
      !visited(detail), // 未入职
    allowed, // 本次可办动作
  };
}

// 原日确认和按实改期互斥，计划改期不能代替实际到岗。
export function choices(
  row: EntryRow,
  view: Entry,
  detail: Arrival,
  visit: Visit,
) {
  const { allowed, ...actions } = available(row, view, detail);
  const plan = view.arrangement?.date || row.effectiveOn;
  const valid = !!plan && actions.actual && verified(view, detail, visit);
  return {
    ...actions,
    arrive: valid && allowed('ARRIVED') && plan === visit.day, // 正式入职
    change: valid && allowed('ACTUAL_DATE') && plan !== visit.day, // 按实申请
  };
}
