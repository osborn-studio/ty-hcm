// 只翻译业务名称，未知识别状态统一指向人工核对。
import type { Decision, Item, View } from './decision';

import { $t } from '@vben/locales';

import { displayTime } from '#/views/app/my-entry/display';
import { entryLabel, entryValue } from '#/views/app/my-entry/shared/labels';
import { deskTime } from '#/views/app/personnel/approval/desk';

// 有公司时区时换算到当地，旧响应保留服务端返回的日期和时间。
export function verificationTime(at?: string, zone?: string) {
  return zone ? deskTime(at, zone) : displayTime(at);
}

// 核验页独立词条，复用填写页的字段名。
export function label(
  key: string,
  values: Record<string, number | string> = {},
) {
  return $t(`personnel-verify.${key}`, values);
}

// 只列核验单支持的项目。
export function field(key: string) {
  if (key === 'identity.expiry') return label('expiry');
  if (key === 'bank.holder') return entryLabel('holder');
  return entryLabel(key);
}

// 填写内容与识别结果分离。材料值可能是内部引用，只呈现已上传状态。
export function entered(key: string, view: Partial<View>) {
  if (key === 'bank.holder') return view.values?.[key] ?? view.values?.name;
  if (key === 'phone') return view.values?.phone ?? view.phone;
  if (key.endsWith('.photo')) return entryLabel('uploaded');
  return entryValue(key, view.values?.[key]);
}

// 没有机器读数的项目使用明确的人工指引。
function manual(key: string, view: Partial<View>) {
  if (key === 'phone') return label('call');
  if (key === 'registration') return label('checkForm');
  if (key === 'materials') return label('checkFiles');
  if (key.startsWith('bank.')) return entryLabel('BANK_CARD');
  const types = view.originals?.map((file) => file.category) ?? [];
  if (
    types.includes('ID_INFO') ||
    (view.values?.['identity.kind'] && view.values['identity.kind'] !== 'CN_ID')
  )
    return entryLabel('ID_INFO');
  if (types.includes('ID_BOTH')) return entryLabel('ID_BOTH');
  if (key === 'identity.photo') return entryLabel('ID_BOTH');
  return entryLabel(key === 'identity.expiry' ? 'ID_BACK' : 'ID_FRONT');
}

const readable = new Set([
  'BLURRED',
  'DIFFERENCE',
  'EXPIRED',
  'MATCH',
  'UNNAMED',
]);

// 识别不能用时只指向正确的原件，不沿用旧读数。
export function comparison(row: Item, view: Partial<View>) {
  const key = row.item ?? '';
  const code = row.recognitionHint ?? '';
  const skip = ['materials', 'phone', 'registration'].includes(key);
  const read = readable.has(code);
  const caption =
    code === 'MATCH' && key === 'identity.expiry' ? 'valid' : code;
  const hint = read || code === 'PENDING' ? caption : 'MANUAL';
  const value = read
    ? entryValue(key, view.recognizedValues?.[key])
    : undefined;
  return {
    text: label(skip ? 'skip' : hint),
    reading: value || manual(key, view),
    recognized: value,
    source: manual(key, view),
    color: tone(code),
  };
}

// 一致、可疑和无法识别采用不同颜色，保留文字。
function tone(code: string) {
  if (code === 'MATCH') return 'green';
  if (code === 'DIFFERENCE' || code === 'EXPIRED') return 'red';
  if (code === 'BLURRED' || code === 'UNNAMED') return 'orange';
  return 'default';
}

// 退回说明始终与内部核验说明区分。
export function placeholder(row: Item, draft: Decision) {
  if (draft.choice === 'return') return label('why');
  if (row.item === 'phone') return label('explainPhone');
  if (row.item === 'bank.holder') return label('explainOwner');
  return label(draft.expired ? 'explainExpiry' : 'explain');
}

// 逐种说明人工处理方式。
export function advice(row: Item, draft: Decision) {
  if (draft.owner === 'other') return label('cardWarning');
  const tips: Record<string, string> = {
    EXPIRED: 'renew',
    BLURRED: 'tooBlurred',
    UNNAMED: 'cardNoName',
    DIFFERENCE: 'mismatch',
  };
  const tip = tips[row.recognitionHint ?? ''];
  return tip ? label(tip) : '';
}
