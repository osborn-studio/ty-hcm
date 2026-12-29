// 图 40 按本次获权动作构造单项更正，原件仅使用归单回执。
const actions = {
  PHONE: 'changePhone', // 直接更正
  NAME: 'requestName', // 姓名审批
  ID: 'requestIdentity', // 证件审批
  CARD: 'requestCard', // 工资卡核对
};
export type Field = keyof typeof actions;
export type Entry = 'card' | 'identity' | 'phone';
export type Draft = {
  reason?: string; // 申请原因
  phone?: string; // 新手机
  number?: string; // 银行卡号
  bank?: string; // 开户银行
  kind?: string; // 证件种类
  value?: string; // 姓名或证件号码
  expiry?: string; // 有效期至
  expiryNote?: string; // 过期说明
  verified?: boolean; // 补证核实
};
export interface Target {
  personId?: string; // 人员定位
  basis?: string; // 版本依据
  name?: string; // 本人姓名
  phone?: string; // 原手机号
  number?: string; // 在用卡号
  identity?: string; // 在用证件
  kind?: string; // 原证件类别
  missing?: boolean; // 待补
  today?: string; // 企业业务日
}
export type Assets = Record<
  string,
  {
    assetId?: string; // 原件定位
    assetEdition?: string; // 当前版本
  }
>;

// 只列出服务端准许的动作。
export function fieldsFor(allowed: string[], entry: Entry) {
  const fields: Record<Entry, Field[]> = {
    card: ['CARD'],
    identity: ['NAME', 'ID'],
    phone: ['PHONE'],
  };
  return fields[entry].filter((field) => allowed.includes(actions[field]));
}

// 卡号不经过数值转换。
export function cardDigits(input = '') {
  const value = input.replaceAll(' ', '');
  return /^\d{12,19}$/.test(value) ? value : undefined;
}

// 普通更正仅交证明，恢复后补证另需资料页或两面。
export function materialSlots(field: Field, missing?: boolean, kind?: string) {
  if (field === 'PHONE') return [];
  if (field === 'CARD') return ['BANK_CARD'];
  if (field !== 'ID' || !missing) return ['PROOF'];
  return kind === 'CN_ID'
    ? ['ID_FRONT', 'ID_BACK', 'PROOF']
    : ['ID_INFO', 'PROOF'];
}

// 所有失败只映射安全文案。
export function profileIssue(error: {
  code?: number;
  reason?: unknown;
  message?: string;
}) {
  if ([401, 403, 404].includes(error.code ?? 0)) return 'transfer';
  if (error.code === 409 && error.reason === 'PER_DOCUMENT_DUPLICATE')
    return 'duplicate';
  return error.code === 409 ? 'changed' : 'failed';
}

// 经办不能改持卡人。
function card(target: Target, draft: Draft, assets: Assets) {
  const number = cardDigits(draft.number);
  const bank = draft.bank?.trim();
  const holder = target.name;
  if (
    !number ||
    number === cardDigits(target.number) ||
    !bank ||
    !holder ||
    [...bank].length > 60
  )
    return;
  return {
    number,
    bank,
    holder,
    photoId: assets.BANK_CARD?.assetId,
    photoEdition: assets.BANK_CARD?.assetEdition,
  };
}

// 证件申请附有效期，已过期需写明核实情况。
function identity(field: Field, target: Target, draft: Draft, assets: Assets) {
  const value = draft.value?.trim();
  if (!value || (field === 'NAME' && value === target.name)) return;
  const proof = {
    proofId: assets.PROOF?.assetId,
    proofEdition: assets.PROOF?.assetEdition,
  };
  if (field === 'NAME') return { field, value, ...proof };
  // 不可用的旧原件不能作为新值。
  const { kind, expiry } = draft;
  if (!kind || !expiry || (target.missing && !draft.verified)) return;
  if (!target.missing && kind === target.kind && value === target.identity)
    return;
  const expired = target.today && expiry < target.today;
  const expiryNote = expired ? draft.expiryNote?.trim() : undefined;
  if (expired && !expiryNote) return;
  return { field, value, ...proof, kind, expiry, expiryNote };
}

// 手机号按现有业务规则只支持大陆号码。
function mobile(target: Target, draft: Draft) {
  const phone = draft.phone?.replaceAll(/[ ()-]/g, '');
  const previous = target.phone?.replaceAll(/[ ()-]/g, '').replace(/^\+86/, '');
  if (phone && /^1\d{10}$/.test(phone) && phone !== previous)
    return { region: '86', phone };
}

// 只携带所选字段需要的材料，不发送整个详情或表单。
export function changeInput(
  field: Field,
  target: Target,
  draft: Draft,
  assets: Assets = {},
) {
  const { personId, basis } = target;
  const reason = draft.reason?.trim();
  if (!personId || !basis || !reason) return;
  // 照片或证明上传中不能使用旧回执。
  const slots = materialSlots(field, target.missing, draft.kind);
  if (slots.some((key) => !assets[key]?.assetId || !assets[key]?.assetEdition))
    return;
  const update = change(field, target, draft, assets);
  if (update) return { personId, basis, reason, ...update };
}

// 不混合不同办理用途的字段。
function change(field: Field, target: Target, draft: Draft, assets: Assets) {
  if (field === 'PHONE') return mobile(target, draft);
  if (field === 'CARD') return card(target, draft, assets);
  return identity(field, target, draft, assets);
}
