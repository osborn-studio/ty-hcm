import type {
  hearingtestservicev1_TestComboItemDetail,
  hearingtestservicev1_TestItem,
  screeningservicev1_MissingReason,
  screeningservicev1_TestResult,
} from '#/api';

/** 耳镜结果展示行。 */
export interface OtoscopyResultRow {
  /** 检测条目唯一标识。 */
  key: number;
  /** 含侧别的检测条目名称。 */
  label: string;
  /** 格式化后的检测结果。 */
  value: string;
}

/** 缺测原因展示文案。 */
const missingReasonLabels: Record<screeningservicev1_MissingReason, string> = {
  DEVICE_FAULT: '设备故障',
  MISSING_REASON_UNSPECIFIED: '未说明',
  OTHER: '其他',
  REFUSED: '受试者拒绝',
};

/** 将条目侧别转换为中文。 */
function sideLabel(item: hearingtestservicev1_TestItem): string {
  if (item.side === 'LEFT') return '左耳';
  if (item.side === 'RIGHT') return '右耳';
  return '';
}

/** 生成不会混淆左右耳的展示标签。 */
function resultLabel(item: hearingtestservicev1_TestItem): string {
  const name = item.name || item.code || '未命名项目';
  const side = sideLabel(item);
  return side ? `${side} · ${name}` : name;
}

/** 将枚举存储值转换为目录展示标签。 */
function enumValue(item: hearingtestservicev1_TestItem, value: string): string {
  const option = item.enumOptions?.find((entry) => entry.value === value);
  return option?.label || value;
}

/** 格式化缺测信息。 */
function missingValue(result: screeningservicev1_TestResult): string {
  const reason = result.missingReason || 'MISSING_REASON_UNSPECIFIED';
  const note = result.missingNote?.trim();
  return note
    ? `缺测：${missingReasonLabels[reason]}（${note}）`
    : `缺测：${missingReasonLabels[reason]}`;
}

/** 按条目定义格式化检测值。 */
function resultValue(
  item: hearingtestservicev1_TestItem,
  result: screeningservicev1_TestResult,
): string {
  if (result.isMissing) return missingValue(result);
  if (result.valueNum !== undefined) {
    return item.unit
      ? `${result.valueNum} ${item.unit}`
      : String(result.valueNum);
  }
  const value = result.valueStr?.trim() || '';
  return item.dataType === 'ENUM' && value ? enumValue(item, value) : value;
}

/** 关联当前组合条目和已录结果，生成耳镜报告展示行。 */
export function buildOtoscopyResultRows(
  definitions: hearingtestservicev1_TestComboItemDetail[],
  results: screeningservicev1_TestResult[],
): OtoscopyResultRow[] {
  const resultByItemId = new Map(
    results
      .filter((result) => result.itemId !== undefined)
      .map((result) => [result.itemId, result]),
  );
  return definitions.flatMap((definition) => {
    const item = definition.item;
    const itemId = item?.id ?? definition.testItemId;
    const result =
      itemId === undefined ? undefined : resultByItemId.get(itemId);
    const value = item && result ? resultValue(item, result) : '';
    return item && itemId !== undefined && value
      ? [{ key: itemId, label: resultLabel(item), value }]
      : [];
  });
}
