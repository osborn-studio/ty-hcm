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
  zone?: string; // 公司时区
  actions?: string[]; // 本次获准办理的事项
  businessDay?: string; // 账套当地业务日
  facts?: Fact[]; // 到店和核实记录
  takeoverRequired?: boolean; // 原经办已经失效
} & Omit<Partial<Detail>, 'facts'>;
export interface Visit {
  day: string; // 实际日期
  matched: boolean; // 当场亲验无误
  today?: string; // 公司业务日
}

// 仅取证件原件及线稿中的八项，排除代录原因和内部核验意见。
export function identity(view: Entry) {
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
        (item) =>
          item.assetId &&
          item.edition &&
          ['ID_FRONT', 'ID_BACK', 'ID_INFO', 'ID_BOTH'].includes(
            item.category ?? '',
          ),
      ) ?? [], // 当前版本证件照
  };
}

// 待到岗离开后立即作废回调，包括已开始读取的照片。
export function photoAccess<T>(
  valid: () => boolean,
  load: () => Promise<T>,
  ack: (key: string) => Promise<unknown>,
) {
  // 先验再读，返回后再核当前窗口。
  function check() {
    if (!valid()) throw new DOMException('查验已结束', 'AbortError');
  }
  return {
    async read() {
      check();
      const result = await load();
      check();
      return result;
    },
    async shown(key: string) {
      check();
      await ack(key);
      check();
    },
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
    ['REPORTED', 'INSPECTED'].includes(detail.state ?? '')
  )
    return true;
  const facts = detail.facts ?? [];
  if (detail.state === 'MESSAGE' && !facts.length) return true;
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

// 代录只能使用本人认可或已完成当面核对的结果。
export function acknowledged(view: Entry) {
  if (view.confirmation === '本人说有误') return false;
  return (
    view.mode === 'SELF' ||
    ['本人已确认', '已当面核对'].includes(view.confirmation ?? '')
  );
}

// 原动作和原单状态共同决定是否还在查验窗口。
export function inspectable(row: EntryRow, detail: Arrival) {
  return (
    detail.executionState === 'READY' &&
    row.progress?.startsWith('待到岗') === true &&
    (detail.actions ?? row.actions)?.some((key) =>
      ['ACTUAL_DATE', 'MISMATCH', 'ARRIVED'].includes(key),
    ) === true
  );
}

// 原日确认和按实改期互斥，计划改期不能代替实际到岗。
export function choices(
  row: EntryRow,
  view: Entry,
  detail: Arrival,
  visit: Visit,
) {
  const allowed = (key: string) =>
    !!(detail.actions ?? row.actions)?.includes(key);
  const inspect = view.stage === 'ARRIVAL' && inspectable(row, detail);
  const actual = inspect && (allowed('ACTUAL_DATE') || allowed('ARRIVED'));
  const plan = view.arrangement?.date || row.effectiveOn;
  // 无业务日的旧接口只在服务端明确允许原日确认时开放。
  const date = !!visit.day && (!visit.today || visit.day <= visit.today);
  const ready =
    actual &&
    date &&
    visit.matched &&
    acknowledged(view) &&
    !unresolved(detail) &&
    !conflicting(detail);
  const valid =
    ready && !!plan && (!detail.actualDay || detail.actualDay === visit.day);
  return {
    actual,
    inspect, // 亲验窗口
    arrive: valid && allowed('ARRIVED') && plan === visit.day, // 正式入职
    change: valid && allowed('ACTUAL_DATE') && plan !== visit.day, // 改期
    absent:
      allowed('NO_SHOW') &&
      detail.executionState === 'READY' &&
      !visited(detail), // 未入职
    mismatch: inspect && allowed('MISMATCH'), // 待核实
  };
}
