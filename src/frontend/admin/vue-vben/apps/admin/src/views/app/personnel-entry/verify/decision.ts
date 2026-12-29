// 入职核验只根据获准的项目、照片回执和经办人的选择生成决定。
import type { PersonnelGroups, PersonnelResult } from '#/api';

export type View = PersonnelResult<
  PersonnelGroups['verify']['ReadEntryVerification']
>;
export type Item = Partial<NonNullable<View['items']>[number]>;
export type Original = NonNullable<View['originals']>[number];
export type Evidence = Record<string, string>; // 本版原件展示凭据，空串为还没展示
export interface Decision {
  choice?: 'pass' | 'return'; // 经办人手工选择
  note?: string; // 核验说明或员工可见的退回原因
  expired?: boolean; // 到入职日是否已过期
  owner?: 'other' | 'self'; // 人工确认卡片归属
}

export type Drafts = Record<string, Decision>; // 未保存的核验结果，按字段分开

const doubtful = new Set(['BLURRED', 'DIFFERENCE', 'EXPIRED', 'UNNAMED']);
const forms: Record<string, string> = {
  registration: 'REGISTRATION',
  materials: 'MATERIALS',
};

// 只重核待处理项，同一优先级保留原顺序。
export function classify(rows: Item[] = []) {
  const pending = rows.filter((row) => row.item && row.state === 'PENDING');
  const passed = rows.filter((row) => row.item && row.state === 'PASSED');
  const issue = (row: Item) => doubtful.has(row.recognitionHint ?? '');
  const first = pending.filter((row) => issue(row));
  const ordered = [...first, ...pending.filter((row) => !issue(row))];
  return {
    pending: ordered,
    passed,
    // 沿用的已通过项只供点名退回，不进入待核验列表。
    editable: [...ordered, ...passed.filter((row) => row.canReturn)],
    issues: first.length,
  };
}

// 按当前授权的原件类型选取核验依据，证件整件需要两面。
export function proofSlots(row: Item, seen: Evidence): string[] {
  const key = row.item ?? '';
  if (key.startsWith('bank.')) return ['BANK_CARD'];
  if (key === 'name' || key.startsWith('identity.')) {
    if ('ID_INFO' in seen) return ['ID_INFO'];
    if ('ID_BOTH' in seen) return ['ID_BOTH'];
    if (key === 'identity.expiry') return ['ID_BACK'];
    return key === 'identity.photo' ? ['ID_FRONT', 'ID_BACK'] : ['ID_FRONT'];
  }
  const slot = forms[key];
  return slot ? [slot] : [];
}

// 完整展示全部所需原件后才可使用该项凭据。
export function evidence(row: Item, seen: Evidence) {
  const slots = proofSlots(row, seen);
  const first = slots[0];
  if (first && slots.every((key) => seen[key])) return seen[first];
}

// 无电子原件的登记表和其他材料由经办人填写核对说明。
function byNote(key: string, seen: Evidence) {
  const category = forms[key];
  return key === 'phone' || Boolean(category && !(category in seen));
}

// 核验与退补均须按本次展示的原件核对，不能沿用旧凭据。
function ready(row: Item, seen: Evidence) {
  if (!row.item || !row.generation) return false;
  return byNote(row.item, seen) || Boolean(evidence(row, seen));
}

// 待核及沿用项均只按本次单项标记开放退回。
export function returnEligible(row: Item, seen: Evidence) {
  return (
    row.canReturn === true &&
    (row.state === 'PENDING' || row.state === 'PASSED') &&
    ready(row, seen)
  );
}

// 持卡人有明确异人结论时只可退回。
export function eligible(row: Item, draft: Decision, seen: Evidence) {
  if (row.state !== 'PENDING') return false;
  if (row.item === 'bank.holder' && draft.owner === 'other') return false;
  return ready(row, seen);
}

// 人工核实与机器提示彼此独立，系统不代选结论。
export function needsNote(row: Item, draft: Decision, seen: Evidence) {
  return (
    draft.choice === 'return' ||
    row.item === 'bank.holder' ||
    draft.expired ||
    doubtful.has(row.recognitionHint ?? '') ||
    byNote(row.item ?? '', seen)
  );
}

// 通过还需补足有效期、持卡人两类专项判断。
function checked(row: Item, draft: Decision, seen: Evidence) {
  if (draft.choice === 'return') return returnEligible(row, seen);
  if (draft.choice !== 'pass' || !eligible(row, draft, seen)) return false;
  if (row.item === 'identity.expiry') return draft.expired !== undefined;
  if (row.item === 'bank.holder') return draft.owner === 'self';
  return true;
}

// 不为非有效期项目附带过期判断。
export function decide(row: Item, draft: Decision, seen: Evidence) {
  if (!checked(row, draft, seen)) return;
  const explanation = draft.note?.trim() ?? '';
  if (explanation.length > 500 || (!explanation && needsNote(row, draft, seen)))
    return;
  const pass = draft.choice === 'pass';
  return {
    item: row.item,
    generation: row.generation,
    pass,
    verified: true,
    explanation,
    readKey: evidence(row, seen),
    otherOwner: row.item === 'bank.holder' && draft.owner === 'other',
    ownerConfirmed:
      row.item === 'bank.holder' && pass && draft.owner === 'self',
    ...(pass && row.item === 'identity.expiry'
      ? { expired: draft.expired }
      : {}),
  };
}

// 有退回、缺项或无有效回执时不能提交审批。
export function summarize(rows: Item[], drafts: Drafts, seen: Evidence) {
  const { editable, passed } = classify(rows);
  const selected = editable.filter((row) => drafts[row.item ?? '']?.choice);
  const returns = selected.filter(
    (row) => drafts[row.item ?? '']?.choice === 'return',
  ).length;
  const valid = selected.every((row) =>
    decide(row, drafts[row.item ?? ''] ?? {}, seen),
  );
  const complete =
    rows.length > 0 && rows.length === passed.length + selected.length;
  return { selected, returns, valid, submit: complete && valid && !returns };
}
