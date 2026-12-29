import type { Detail } from '../issue';

// 代录提交、分块上传、受控查看和当面核对都绑定当前原单。
import type { MaterialPart, PersonnelGroups } from '#/api';
import type { EntryData } from '#/views/app/my-entry/shared';
import type { PhotoSource } from '#/views/app/personnel/shared/photo-viewer';

import { materialSlot } from './permissions';

type Original = NonNullable<Detail['originals']>[number];
type Item = Partial<NonNullable<Detail['items']>[number]>;
type Page = { items?: Item[] } & Omit<Partial<Detail>, 'items'>;
type Viewer = {
  read: PersonnelGroups['verify']['ViewEntryMaterial']; // 本次受控读取
  shown: PersonnelGroups['verify']['AckEntryMaterialView']; // 完整展示后的确认
};
type Proofs = Record<string, string>;

// 照片、只读核对信息不属于资料修改项。
const textFields = new Set([
  'bank.name',
  'bank.number',
  'identity.kind',
  'identity.number',
  'name',
  'phone',
]);

// 提交只带本次开放并有变化的字段。照片走独立的材料接口。
export function proxyChange(
  detail: Page,
  data: EntryData,
  submit: boolean,
  reason?: string,
) {
  const values: Record<string, string> = {};
  for (const field of data.allowed) {
    if (!textFields.has(field)) continue;
    const next = data.values[field];
    if (next !== undefined && next !== detail.values?.[field])
      values[field] = next;
  }
  // 重新确认安排和异议说明属于签送内容。
  return {
    target: detail.target,
    submit,
    updateMask: Object.keys(values),
    values,
    ...(submit ? { checked: detail.checked } : {}),
    ...(reason?.trim() ? { correctionReason: reason.trim() } : {}),
  };
}

// 重传和后续分块使用相同的材料版本和请求号。
export function uploadRequest(
  detail: Page,
  category: string,
  part: MaterialPart,
) {
  const previous = detail.originals?.find((item) => item.category === category);
  return {
    ...part,
    target: detail.target,
    category,
    sequence: previous?.sequence ?? 1,
    edition: String(BigInt(previous?.edition ?? '0') + BigInt(1)),
  };
}

// 每个查看回执必须与原件、版本及当前人一致。
function source(
  file: Original,
  caseId: string,
  api: Viewer,
  keys: Proofs,
): PhotoSource {
  const { assetId, edition, category } = file;
  const request = { caseId, assetId, edition };
  return {
    read: () => api.read(request),
    async shown(readKey) {
      await api.shown({ ...request, readKey });
      if (category) keys[category] = readKey;
    },
  };
}

// 交给共用照片控件按次读取，不构造图片地址。
export function materialSources(detail: Page, api: Viewer, keys: Proofs) {
  const result: Record<string, PhotoSource> = {};
  const id = detail.target?.caseId;
  if (!id) return result;
  for (const file of detail.originals ?? []) {
    if (file.category && file.assetId && file.edition)
      result[materialSlot(file.category)] = source(file, id, api, keys);
  }
  return result;
}

// 姓名和证件正面共用依据，有效期在国徽面，银行卡各项共用卡照。
function proofFor(item: string, keys: Proofs) {
  if (item.startsWith('bank.')) return keys.BANK_CARD;
  if (item === 'registration') return keys.ENTRY_FORM;
  if (item === 'materials') return keys.OTHER;
  if (keys.ID_BOTH || keys.ID_INFO) return keys.ID_BOTH || keys.ID_INFO;
  if (!keys.ID_FRONT || !keys.ID_BACK) return;
  return item === 'identity.expiry' ? keys.ID_BACK : keys.ID_FRONT;
}

// 电话项不传图片凭据。
function witnessItem(item: string, generation: number, keys: Proofs) {
  if (item === 'phone') return { generation, readKey: undefined };
  const readKey = proofFor(item, keys);
  if (!readKey) invalid();
  return { generation, readKey };
}

// 相同原件类别也必须重新核对当前回执。
function checkProofs(detail: Page, keys: Proofs) {
  // 原件更换后，逐一重新打开本代原件，拒绝使用其他槽位的回执。
  const categories = detail.originals?.map((file) => file.category);
  if (categories?.some((key) => !key || !keys[key])) invalid();
  if (categories && Object.keys(keys).some((key) => !categories.includes(key)))
    invalid();
}

// 待本人认可的异议须逐项带上当前代次。
export function witnessRequest(
  detail: Page,
  keys: Proofs,
  checked: string[],
  reason: string,
) {
  if (
    !reason.trim() ||
    !detail.items?.length ||
    (detail.dispute && detail.dispute !== 'ACCEPT')
  )
    invalid();
  const items: Record<string, ReturnType<typeof witnessItem>> = {};
  const acknowledged: Record<string, number> = {};
  checkProofs(detail, keys);
  for (const { item, generation } of detail.items) {
    if (!item || !generation || !checked.includes(item)) invalid();
    items[item] = witnessItem(item, generation, keys);
    if (detail.disputed?.includes(item)) acknowledged[item] = generation;
  }
  return {
    target: detail.target,
    loginReason: reason.trim(),
    items,
    acknowledged,
  };
}

// 仅抛出分类，不在异常中携带用户填写内容。
function invalid(): never {
  throw Object.assign(new Error('PER_INVALID'), { code: 400 });
}

// 回读时保留仍获准且本地确实修改的输入，其他字段以最新值为准。
export function mergeProxy(
  before: Proofs,
  mine: Proofs,
  latest: Proofs,
  allowed: string[],
) {
  const values = { ...latest };
  for (const key of allowed) {
    const value = mine[key];
    if (value !== undefined && value !== before[key]) values[key] = value;
  }
  return values;
}

// 和草稿保存复用同一套允许提交的字段口径。
export function proxyDirty(detail: Page, data: EntryData) {
  return proxyChange(detail, data, false).updateMask.length > 0;
}
