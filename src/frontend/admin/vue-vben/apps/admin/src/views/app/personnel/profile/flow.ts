// 资料办理按本次工作重新取依据，不用草稿的原值覆盖当前详情。
import type { DailyRow } from '../roster-daily';
import type { Field, Target } from './change';
import type { MaterialPart, PersonnelGroups, PersonnelResult } from '#/api';

type Roster = PersonnelGroups['roster'];
type Basis = Partial<PersonnelResult<Roster['ReadCardBasis']>>;
type Reader = {
  ReadProfileBasis: (input: {
    field: string;
    personId: string;
  }) => Promise<Basis>; // 资料依据
  ReadCardBasis: (input: { personId: string }) => Promise<Basis>; // 卡依据
};
export type Current = Target & { pending: boolean }; // 待核状态

// 已清除和待补项均不带旧值。
function previous(row: DailyRow, field: Field) {
  const values = row.fields ?? {};
  const group = field === 'CARD' ? 'bank' : 'identity';
  const missing =
    values[`${group}.missing`] === 'true' || !!values[`${group}.clearedOn`];
  if (field === 'PHONE') return { phone: values.phone };
  if (field === 'NAME') return {};
  if (missing) return { missing };
  if (field === 'CARD') return { number: values['bank.number'] };
  return { kind: values['identity.kind'], identity: values['identity.number'] };
}

// 卡和其他更正采用各自的业务依据。
function readBasis(api: Reader, personId: string, field: Field) {
  return field === 'CARD'
    ? api.ReadCardBasis({ personId })
    : api.ReadProfileBasis({ personId, field });
}

// 按所选字段取得服务端对全部在职范围的一次核验。
export async function loadBasis(
  api: Reader,
  row: DailyRow,
  field: Field,
  today?: string,
): Promise<Current> {
  const personId = row.personId;
  if (!personId) throw Object.assign(new Error('PER_FORBIDDEN'), { code: 403 });
  const reply = await readBasis(api, personId, field);
  if (!reply.basis || reply.personId !== personId)
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  return {
    ...previous(row, field),
    basis: reply.basis,
    personId,
    today,
    name: row.fields?.name,
    pending: !!reply.pending,
  };
}

export interface Slot {
  field: Field; // 更正用途
  category: string; // 材料种类
  edition?: string; // 上一份归单版本
}

// 续传始终使用同一业务槽位与请求号。
export function materialInput(target: Target, slot: Slot, part: MaterialPart) {
  const edition = String(BigInt(slot.edition || '0') + 1n);
  return {
    ...part,
    personId: target.personId,
    basis: target.basis,
    purpose: slot.field,
    category: slot.category,
    sequence: 1,
    edition,
  };
}

type Writer = Pick<
  Roster,
  'ChangeProfileIdentity' | 'ChangeProfilePhone' | 'SubmitCard'
>;
type Change = Parameters<Roster['ChangeProfileIdentity']>[0] &
  Parameters<Roster['ChangeProfilePhone']>[0] &
  Parameters<Roster['SubmitCard']>[0];

// 不混用审批、核对与立即生效的调用。
export function saveChange(api: Writer, input: Change) {
  if (input.phone) return api.ChangeProfilePhone(input);
  if (input.number) return api.SubmitCard(input);
  return api.ChangeProfileIdentity(input);
}
