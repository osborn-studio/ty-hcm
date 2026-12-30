// 图 17 只展示本单代录授权的填写项、材料类别和四类比对提示。
import type { Detail } from '../issue';

// 共用填写组件按资料分类，原件接口按上传类别。
export function materialSlot(category: string) {
  if (category === 'ENTRY_FORM') return 'REGISTRATION';
  return category === 'OTHER' ? 'MATERIALS' : category;
}

// 上传时必须仍在本单返回的可传类别内。
export function materialCategory(slot: string, categories: string[] = []) {
  const category = categories.find((item) => materialSlot(item) === slot);
  if (!category) throw Object.assign(new Error('PER_INVALID'), { code: 403 });
  return category;
}

// 退回、改错后的材料和普通资料各自按本次范围过滤。
export function proxyAllowed(page: Partial<Detail>) {
  const choices: Record<string, string[]> = {
    registration: ['ENTRY_FORM'],
    materials: ['OTHER'],
    'identity.photo': ['ID_FRONT', 'ID_BACK', 'ID_BOTH', 'ID_INFO'],
    'bank.photo': ['BANK_CARD'],
  };
  return (page.editable ?? []).filter((key) => {
    const files = choices[key];
    return (
      !files || files.some((category) => page.categories?.includes(category))
    );
  });
}

// 未识别的提示不按原文展示。
export function proxyHints(hints: Record<string, string> = {}) {
  const names = new Map([
    ['一致', 'SAME'],
    ['不一致', 'DIFFERENCE'],
    ['不可用', 'MANUAL'],
    ['卡上没有姓名', 'UNNAMED'],
    ['看不清', 'BLURRED'],
  ]);
  const result: Record<string, string> = {};
  for (const [key, value] of Object.entries(hints)) {
    const hint = names.get(value);
    if (hint) result[key] = hint;
  }
  return result;
}
