// 受试者基础信息允许展示的原始值类型。
export type SubjectDisplayValue = boolean | null | number | string | undefined;

// 描述列表中的一行基础信息。
export interface SubjectInfoRow {
  key: string;
  label: string;
  span?: number;
  value: SubjectDisplayValue;
}

// 医生检测页顶部卡片所需的最小受试者字段。
export interface SubjectCardInfo {
  age?: number;
  gender?: string;
  name?: string;
  subjectNo?: string;
}

// 判断基础信息是否有可展示值；0 和 false 都是有效业务值。
export function hasDisplayValue(value: SubjectDisplayValue): boolean {
  if (value === null || value === undefined) {
    return false;
  }
  if (typeof value !== 'string') {
    return true;
  }
  const text = value.trim();
  return text !== '' && text !== '—';
}

// 将有值的基础信息转为展示文本，空值统一返回空串。
export function toDisplayText(value: SubjectDisplayValue): string {
  if (!hasDisplayValue(value)) {
    return '';
  }
  return typeof value === 'string' ? value.trim() : String(value);
}

// 性别仅展示明确的男女值，未知或未指定按空值处理。
export function genderDisplayText(gender?: string): string {
  if (gender === 'MALE' || gender === '男') {
    return '男';
  }
  if (gender === 'FEMALE' || gender === '女') {
    return '女';
  }
  return '';
}

// 过滤描述列表中的空字段，避免渲染空标签或旧版占位符。
export function compactInfoRows(rows: SubjectInfoRow[]): SubjectInfoRow[] {
  return rows.filter((row) => hasDisplayValue(row.value));
}

// 生成检测页受试者卡片元信息，并避免出现多余分隔符。
export function subjectCardMetaParts(subject: SubjectCardInfo): string[] {
  return [
    hasDisplayValue(subject.subjectNo)
      ? `编号：${toDisplayText(subject.subjectNo)}`
      : '',
    hasDisplayValue(subject.age) ? `${toDisplayText(subject.age)}岁` : '',
    genderDisplayText(subject.gender),
  ].filter((part) => hasDisplayValue(part));
}
