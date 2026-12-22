// 协议省略空集合合法，显式错误绝不能回退为空。
import { bookEpoch } from '#/stores/book-epoch';

// 只接收无损十进制字符串。
export function decimal(value: unknown): value is string {
  return typeof value === 'string' && /^(?:0|[1-9]\d*)$/u.test(value);
}

// 列表和计数分别校验，禁止用本地条数覆盖服务端大整数。
export function validRows(rows: unknown, total: unknown) {
  if (rows !== undefined && !Array.isArray(rows)) return false;
  const length = rows?.length ?? 0;
  if (total === undefined) return true;
  return (
    decimal(total) &&
    (length === 0 ? total === '0' : BigInt(total) >= BigInt(length))
  );
}

// 只持久化本页签的登录选账代次与非敏感区域名，绝不保存对象或正文。
function stamp() {
  const epoch = bookEpoch.capture();
  return epoch ? [epoch.login, epoch.choice].join(':') : '';
}
const key = `${bookEpoch.key}-scope-notice`;
const areas = ['cases', 'flow', 'scope'] as const;
export type Area = (typeof areas)[number];

// 同账重进只恢复实际失权区，单项标识仍限于内存。
export function markChanged(changed: ReadonlySet<Area>) {
  try {
    const current = stamp();
    if (current && changed.size > 0)
      sessionStorage.setItem(key, [current, ...changed].join('|'));
    else sessionStorage.removeItem(key);
  } catch {
    console.error('[工作台] 无法保存核对提示');
  }
}

// 旧标记没有来源区，保守要求三区复核。换身份或选账后旧原因失效。
export function changedAreas(): Set<Area> {
  try {
    const current = stamp();
    const raw = sessionStorage.getItem(key);
    if (!current || !raw) return new Set();
    if (raw === current) return new Set(areas);
    const [saved, ...names] = raw.split('|');
    if (saved === current)
      return new Set(areas.filter((area) => names.includes(area)));
  } catch {
    console.error('[工作台] 无法读取核对提示');
  }
  return new Set();
}

export function hasChanged() {
  return changedAreas().size > 0;
}

// 仅在当前文档的同一登录和选择内保留拒绝标识。不持久化标题、内容或对象号。
let rejected:
  | { cases: Set<string>; flow: Set<string>; stamp: string }
  | undefined;
export function deniedItems() {
  const current = stamp();
  if (!current || current !== rejected?.stamp) {
    rejected = {
      stamp: current,
      cases: new Set<string>(),
      flow: new Set<string>(),
    };
  }
  return rejected;
}
