import type { DailyRow } from '../roster-daily';
import type { Assets, Field, Target } from './change';

// 资料办理按本次工作重新取依据，不用草稿的原值覆盖当前详情。
import type { MaterialPart, PersonnelGroups, PersonnelResult } from '#/api';

import { maskedItem } from '../detail/model';

type Roster = PersonnelGroups['roster'];
// 已归单材料按实际办理回执读取，不自行补原件。
type ProfileBasis = Partial<PersonnelResult<Roster['ReadProfileBasis']>>;
type CardBasis = Partial<PersonnelResult<Roster['ReadCardBasis']>>;
type Material = NonNullable<ProfileBasis['materials']>[number];
type Reader = {
  ReadCardBasis: (input: { personId: string }) => Promise<CardBasis>; // 卡依据
  ReadProfileBasis: (input: {
    field: string;
    personId: string;
  }) => Promise<ProfileBasis>; // 资料依据
};
export type Current = { assets: Assets; pending: boolean } & Target; // 待核状态

// 每种用途只读本表单中第一个槽位，不能从其他业务恢复。
function attached(field: Field, materials: Material[] = []) {
  const assets: Assets = {};
  const slots = {
    PHONE: [],
    CARD: ['BANK_CARD'],
    NAME: ['PROOF'],
    ID: ['ID_FRONT', 'ID_BACK', 'ID_INFO', 'PROOF'],
  };
  const allowed: string[] = slots[field];
  for (const { category, sequence, assetId, edition } of materials) {
    if (!category || sequence !== 1 || !allowed.includes(category)) continue;
    if (assetId && edition)
      assets[category] = { assetId, assetEdition: edition };
  }
  return assets;
}

// 已清除和待补项均不带旧值，旧号码只带遮住后的后四位用来对照。
function previous(row: DailyRow, field: Field) {
  const values = row.fields ?? {};
  const group = field === 'CARD' ? 'bank' : 'identity';
  const missing =
    values[`${group}.missing`] === 'true' || !!values[`${group}.clearedOn`];
  if (field === 'PHONE') return { phone: values.phone };
  if (field === 'NAME') return {};
  if (missing) return { missing };
  const tail = maskedItem(row, `${group}.number`);
  return field === 'CARD' ? { tail } : { kind: values['identity.kind'], tail };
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
  const { personId, fields } = row;
  if (!personId) throw Object.assign(new Error('PER_FORBIDDEN'), { code: 403 });
  const reply = await readBasis(api, personId, field);
  const mismatch = 'field' in reply && reply.field && reply.field !== field;
  if (!reply.basis || reply.personId !== personId || mismatch)
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  const base = { ...previous(row, field), personId, today, name: fields?.name };
  return {
    ...base,
    basis: reply.basis,
    pending: 'pending' in reply && !!reply.pending,
    assets: attached(field, reply.materials),
  };
}

export interface Slot {
  field: Field; // 更正用途
  category: string; // 材料种类
  edition?: string; // 上一份归单版本
}

// 续传始终使用同一业务槽位与请求号。
export function materialInput(target: Target, slot: Slot, part: MaterialPart) {
  const edition = String(BigInt(slot.edition || '0') + BigInt(1));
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
