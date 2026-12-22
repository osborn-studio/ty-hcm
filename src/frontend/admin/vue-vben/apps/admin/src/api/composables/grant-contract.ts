// 仅核验线传类型，禁止通过显示文本或浮点数恢复标识。
const maxCount = '18446744073709551615';

// 只接收规范的十进制 uint64，0 与缺失分开处理。
export function grantCount(value: unknown): string | undefined {
  if (typeof value !== 'string' || !/^(?:0|[1-9]\d{0,19})$/u.test(value)) {
    return;
  }
  // 同位数字典序比较，避免超过安全整数后舍入。
  if (value.length === maxCount.length && value > maxCount) return;
  return value;
}

// 所选账套和获权上下文必须同时提供相同的正编号。
export function sameGrantBook(selected: unknown, actual: unknown) {
  return (
    selected === actual &&
    selected !== '0' &&
    grantCount(selected) !== undefined
  );
}

// 编辑输入与本人范围的角色类型不同，整单只允许正 uint32 且不可重复。
export function grantRole(ids: readonly unknown[]) {
  return (
    new Set(ids).size === ids.length &&
    ids.every(
      (id) =>
        typeof id === 'number' &&
        Number.isInteger(id) &&
        id > 0 &&
        id <= 4_294_967_295,
    )
  );
}
