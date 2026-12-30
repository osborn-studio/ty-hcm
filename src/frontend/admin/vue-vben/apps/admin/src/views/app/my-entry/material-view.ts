import type { PhotoSource } from '../personnel/shared/photo-viewer';
import type { Entry } from './workflow';

// 本人查看材料和识别提示只取当次本人投影，不向员工返回识别原文。
import type { PersonnelGroups } from '#/api';

import { displayTime } from './display';
import { entryLabel } from './shared/labels';

type FileRef = NonNullable<Entry['materials']>[number];
type Self = PersonnelGroups['self'];
const slots: Record<string, string> = {
  ENTRY_FORM: 'REGISTRATION',
  OTHER: 'MATERIALS',
};
const categories: Record<string, string> = {
  REGISTRATION: 'ENTRY_FORM',
  MATERIALS: 'OTHER',
};

// 保持代录页已使用的共用槽位名称不变。
export function uploadCode(category: string) {
  return categories[category] ?? category;
}

// 未归单材料及已撤回的旧版本不能取件。
function submitted(files: FileRef[] = []) {
  return files.filter(
    (file) =>
      file.status === 'SUBMITTED' && file.category && file.sequence === 1,
  );
}

// 单据重读时根据材料现状恢复分面与合件。
export function uploadedSlots(files: FileRef[] = []) {
  return submitted(files).map(
    (file) => slots[file.category ?? ''] ?? file.category ?? '',
  );
}

// 查看和展示确认使用同一份原件和同一单据版本。
function source(
  row: Entry,
  file: FileRef,
  self: Self,
  current: () => boolean,
): PhotoSource {
  const { caseId, epoch, revision, version } = row;
  const { assetId, edition } = file;
  const target = { caseId, epoch, revision, version, assetId, edition };
  const send = async (phase: 'SHOWN' | 'VIEW', readKey?: string) => {
    if (!current()) throw new DOMException('已切换单据', 'AbortError');
    const response = await self.UploadMyEntryPhoto({
      ...target,
      phase,
      ...(readKey ? { readKey } : {}),
    });
    if (!current()) throw new DOMException('已切换单据', 'AbortError');
    return response;
  };
  return { read: () => send('VIEW'), shown: (key) => send('SHOWN', key) };
}

// 无取件定位时整列隐藏。
export function materialSources(
  row: Entry | undefined,
  self: Self,
  current: () => boolean,
) {
  if (!row) return;
  const result: Record<string, PhotoSource> = {};
  for (const file of submitted(row.materials)) {
    if (!file.assetId || !file.edition || !file.category) continue;
    result[slots[file.category] ?? file.category] = source(
      row,
      file,
      self,
      current,
    );
  }
  return Object.keys(result).length > 0 ? result : undefined;
}

// 本人只看已下发的可读提示，不可用的连同标题一起隐藏。
export function readingHints(results?: Entry['hints']) {
  const hints: Record<string, string> = {};
  const words: Record<string, string> = {
    一致: 'matches',
    不一致: 'differs',
    看不清: 'unclear',
    卡上没有姓名: 'unnamed',
  };
  for (const [key, text] of Object.entries(results ?? {})) {
    // 有效期的比对基准是入职日，本人不填写证件有效期。
    const name =
      key === 'identity.expiry' && text === '不一致'
        ? 'checkExpiry'
        : words[text];
    if (name) hints[key] = entryLabel(name);
  }
  if (Object.keys(hints).length === 0) return;
  return { ...hints, ...photoHints(hints) };
}

// 只有已上传的证卡才可能补回提示，其他材料不触发查询。
export function waitingForHints(row: Entry) {
  const slots = uploadedSlots(row.materials);
  const front = slots.includes('ID_FRONT') || slots.includes('ID_BOTH');
  const back = slots.includes('ID_BACK') || slots.includes('ID_BOTH');
  return Object.entries(row.hints ?? {}).some(([key, hint]) => {
    if (hint !== '不可用') return false;
    if (key.startsWith('bank.')) return slots.includes('BANK_CARD');
    return key === 'identity.expiry' ? back : front;
  });
}

// 分面列只汇总属于该面的提示。
export function photoHints(hints: Record<string, string>) {
  const front = ['name', 'identity.kind', 'identity.number'];
  const back = ['identity.expiry'];
  const bank = ['bank.name', 'bank.number', 'bank.holder'];
  const keys: Record<string, string[]> = {
    ID_FRONT: front,
    ID_BACK: back,
    ID_BOTH: [...front, ...back],
    BANK_CARD: bank,
  };
  const captions: Record<string, string> = {};
  for (const [slot, fields] of Object.entries(keys)) {
    const rows = fields
      .filter((key) => hints[key])
      .map((key) => `${entryLabel(key)} · ${hints[key]}`);
    if (rows.length > 0) captions[slot] = rows.join(' / ');
  }
  return captions;
}

// 只展示本人有权读取的时间和处理状态。
export function outcome(row?: Entry) {
  const key = row?.answerState;
  const known = [
    'UNCONFIRMED',
    'CONFIRMED',
    'DISPUTED',
    'UPHELD',
    'CORRECTED',
    'REOPEN',
    'WITNESSED',
    'CHECK',
    'ACCEPT',
  ];
  const time = displayTime(row?.proxyAt);
  const status = key && known.includes(key) ? entryLabel(`answer${key}`) : '';
  if (time || status) return { time, status };
}
