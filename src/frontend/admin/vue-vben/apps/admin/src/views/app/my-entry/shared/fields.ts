// 本人和代录共用的授权资料、材料槽位和可选识别结果。
export interface EntryData {
  values: Record<string, string>; // 当前表单
  allowed: string[]; // 服务端本次开放的字段
  both?: boolean; // 一份含两面
  uploaded?: string[]; // 归单的材料类别
  recognized?: Record<string, string>; // 获权查看的识别值
  hints?: Record<string, string>; // 已翻译的识别提示
  reasons?: Record<string, string>; // 逐项退回原因
}

// 顺序与本人填写表单、确认表一致。
const keys = [
  'name',
  'phone',
  'identity.kind',
  'identity.number',
  'bank.name',
  'bank.number',
];

// 未获权且没有现值的字段连标题一起移除。
export function entryFields(data: EntryData) {
  return keys
    .filter(
      (key) => data.allowed.includes(key) || Object.hasOwn(data.values, key),
    )
    .map((key) => ({
      key,
      value: data.values[key] ?? '',
      editable: data.allowed.includes(key),
      group: key.startsWith('bank.') ? 'bank' : 'personal',
    }));
}

// 材料类别和表单字段分别用于上传和补交。
export function materialKey(category: string) {
  if (category === 'BANK_CARD') return 'bank.photo';
  if (category === 'REGISTRATION') return 'registration';
  if (category === 'MATERIALS') return 'materials';
  return 'identity.photo';
}

// 证件类别变更后不复用另一种证件的照片。
function categories(data: EntryData) {
  const kind = data.values['identity.kind'];
  if (kind && kind !== 'CN_ID') return ['ID_INFO'];
  return data.both ? ['ID_BOTH'] : ['ID_FRONT', 'ID_BACK'];
}

// 当前页分面回执优先，未提供分面明细时沿用已齐件标记。
export function entryMaterials(data: EntryData) {
  const slots = [...categories(data), 'BANK_CARD', 'REGISTRATION', 'MATERIALS'];
  return slots
    .map((category) => {
      const key = materialKey(category);
      const editable = data.allowed.includes(key);
      const parts = data.uploaded?.filter((item) => materialKey(item) === key);
      // 有明细时只按对应槽位判断，避免把一面当两面。
      const present = parts?.length
        ? parts.includes(category)
        : Boolean(data.values[key]);
      const required = key.endsWith('.photo');
      return { key, category, editable, present, required };
    })
    .filter((row) => row.editable || row.present);
}

// 缺项仅取可补充的资料，与识别结果无关。
export function missingEntry(data: EntryData) {
  const fields = entryFields(data).filter(
    (row) => row.editable && !row.value.trim(),
  );
  const photos = entryMaterials(data).filter(
    (row) => row.editable && row.required && !row.present,
  );
  return [
    ...fields.map((row) => row.key),
    ...photos.map((row) => row.category),
  ];
}

// 只对同时获准阅读的非空值作比对，不推测没有返回的结果。
export function entryWarnings(data: EntryData) {
  return entryFields(data).flatMap(({ key, value }) => {
    const recognized = data.recognized?.[key];
    return recognized && value && recognized !== value
      ? [{ key, value, recognized }]
      : [];
  });
}

// 文件名称不从浏览器选取的文件取值。
export function materialName(label: string, sequence: number) {
  return `${label} ${sequence}`;
}
