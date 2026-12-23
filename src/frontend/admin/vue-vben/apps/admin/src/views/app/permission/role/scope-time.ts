// 账套时间转换与到期计算共用严格时点解析，避免浏览器区域设置影响授权。
import type { HcmPersonalScopes } from '#/api';

import { zoneLabel } from '../../presentation';

type Context = NonNullable<HcmPersonalScopes['context']>;
type ExpiryRow = { dateFrom?: string; dateTo?: string; until?: string };
interface ExpiryResult {
  /** 距下一次保守重核的毫秒数，无期限时省略。 */
  delay?: number;
  /** 响应内部依据矛盾时立即重核。 */
  invalid: boolean;
}
interface InstantParts {
  /** 不含小数的 UTC 毫秒。 */
  base: bigint;
  /** 最多九位的小数秒。 */
  fraction: bigint;
}
const NANOS_PER_MS = BigInt(1_000_000);
const zonedFormatters = new Map<string, Intl.DateTimeFormat>();
const INSTANT =
  /^(\d{4}-\d{2}-\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.(\d{1,9}))?(Z|[+-]\d{2}:\d{2})$/u;
const WALL = /^(\d{4}-\d{2}-\d{2})T(\d{2}):(\d{2}):(\d{2})$/u;

/** 严格核对日历日，拒绝 Date 自动归一化。 */
function validDay(value: string): boolean {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/u.exec(value);
  if (!match) return false;
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  const date = new Date(0);
  date.setUTCFullYear(year, month - 1, day);
  date.setUTCHours(0, 0, 0, 0);
  return (
    date.getUTCFullYear() === year &&
    date.getUTCMonth() === month - 1 &&
    date.getUTCDate() === day
  );
}

/** 每个时区复用同一格式化器，避免首次交互重复初始化。 */
function zonedFormatter(zone: string): Intl.DateTimeFormat {
  const cached = zonedFormatters.get(zone);
  if (cached) return cached;
  const formatter = new Intl.DateTimeFormat('en-US', {
    timeZone: zone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hourCycle: 'h23',
  });
  zonedFormatters.set(zone, formatter);
  return formatter;
}

/** 运行时确认 IANA 时区有效。 */
export function validTimeZone(zone?: string): boolean {
  // 拒绝固定偏移，授权来源须为命名时区。
  if (!zone || /^[+-]/u.test(zone)) return false;
  try {
    zonedFormatter(zone).format(0);
    return true;
  } catch {
    return false;
  }
}

/** 把 RFC3339 拆成无损的小数秒组成。 */
function instantParts(value?: string): InstantParts | undefined {
  const match = value ? INSTANT.exec(value) : undefined;
  if (!match || !validDay(match[1] ?? '')) return;
  const [, day, hour, minute, second, fraction = '', offset] = match;
  if (Number(hour) > 23 || Number(minute) > 59 || Number(second) > 59) return;
  const base = Date.parse(`${day}T${hour}:${minute}:${second}${offset}`);
  if (!Number.isFinite(base)) return;
  return {
    base: BigInt(base) * NANOS_PER_MS,
    fraction: BigInt(fraction.padEnd(9, '0')),
  };
}

// 先精确相减再比较正负，无效时点不参与判断。
export function compareInstant(left?: string, right?: string) {
  const a = instantParts(left);
  const b = instantParts(right);
  if (!a || !b) return Number.NaN;
  return Number(a.base + a.fraction - b.base - b.fraction);
}

/** 返回严格时点的原生毫秒，调用方仍保留原始字符串。 */
function instantMs(value?: string): number | undefined {
  const parts = instantParts(value);
  return parts
    ? Number((parts.base + parts.fraction) / NANOS_PER_MS)
    : undefined;
}

/** 读取指定时点的账套墙钟字段。 */
function zonedParts(ms: number, zone: string) {
  const parts = zonedFormatter(zone).formatToParts(ms);
  return Object.fromEntries(parts.map((part) => [part.type, part.value]));
}

/** 把严格 RFC3339 转为账套本地秒，原小数文本不进入普通 DOM。 */
export function wallTime(value: string | undefined, zone: string): string {
  const ms = instantMs(value);
  if (ms === undefined || !validTimeZone(zone)) return '';
  try {
    const part = zonedParts(ms, zone);
    return `${part.year}-${part.month}-${part.day}T${part.hour}:${part.minute}:${part.second}`;
  } catch {
    return '';
  }
}

/** 计算某绝对时点在指定时区使用的 UTC 偏移毫秒。 */
function zoneOffset(ms: number, zone: string): number {
  const part = zonedParts(ms, zone);
  const wall = Date.UTC(
    Number(part.year),
    Number(part.month) - 1,
    Number(part.day),
    Number(part.hour),
    Number(part.minute),
    Number(part.second),
  );
  return wall - Math.floor(ms / 1000) * 1000;
}

/** 收集墙钟附近可能适用的偏移，覆盖夏令时两侧。 */
function possibleOffsets(wall: number, zone: string): Set<number> {
  const offsets = new Set<number>();
  for (const hour of [-48, 0, 48]) {
    offsets.add(zoneOffset(wall + hour * 3_600_000, zone));
  }
  return offsets;
}

/** 无歧义墙钟只有一个对应绝对时刻。 */
function uniqueInstant(value: string, zone: string): number | undefined {
  const match = WALL.exec(value);
  if (
    !match ||
    !validDay(match[1] ?? '') ||
    Number(match[2]) > 23 ||
    Number(match[3]) > 59 ||
    Number(match[4]) > 59
  )
    return;
  const wall = Date.parse(`${value}Z`);
  const candidates = [...possibleOffsets(wall, zone)].map(
    (offset) => wall - offset,
  );
  const valid = candidates.filter(
    (ms) => wallTime(new Date(ms).toISOString(), zone) === value,
  );
  return valid.length === 1 ? valid[0] : undefined;
}

/** 墙钟转绝对时刻；达到上限时保留服务端原始小数精度。 */
export function zonedInstant(
  value: string,
  zone: string,
  preserve?: string,
): string | undefined {
  if (!validTimeZone(zone)) return;
  // 不按保留值猜测重叠墙钟的偏移。
  if (
    preserve &&
    value &&
    wallTime(preserve, zone) === value &&
    uniqueInstant(value, zone) !== undefined
  )
    return preserve;
  const absolute = instantParts(value);
  if (absolute) {
    const precise = /\.\d{4,9}(?:Z|[+-]\d{2}:\d{2})$/u.test(value);
    const ms = instantMs(value);
    return precise || ms === undefined ? value : new Date(ms).toISOString();
  }
  const ms = uniqueInstant(value, zone);
  return ms === undefined ? undefined : new Date(ms).toISOString();
}

/** 同账已获权上下文必须齐全且互不冲突。 */
export function contextIssue(
  ...contexts: (Context | undefined)[]
): 'conflict' | 'invalid' | 'missing' | undefined {
  if (
    contexts.length === 0 ||
    contexts.some((item) => !item?.bookId || !item.timeZone)
  )
    return 'missing';
  if (contexts.some((item) => !validTimeZone(item?.timeZone))) return 'invalid';
  const books = new Set(contexts.map((item) => item?.bookId));
  const zones = new Set(contexts.map((item) => item?.timeZone));
  return books.size > 1 || zones.size > 1 ? 'conflict' : undefined;
}

/** 按账套时区生成普通展示文本，缺依据时返回空串。 */
export function formatScopeTime(
  value: string | undefined,
  context: Context | undefined,
  locale = 'zh-CN',
): string {
  const zone = context?.timeZone;
  if (!value || !zone || contextIssue(context)) return '';
  const wall = wallTime(value, zone);
  if (!wall) return '';
  // 保留非零小数秒，回拨日按该瞬间的实际偏移消除歧义。
  const fraction = value.match(/\.\d+/u)?.[0] ?? '';
  const suffix = /[1-9]/u.test(fraction) ? fraction : '';
  return `${wall.replace('T', ' ') + suffix}（${instantZone(
    zone,
    locale,
    Date.parse(value),
  )}）`;
}

// 按绝对时点取时区名称，不能用同日中午的夏令时状态代替。
function instantZone(zone: string, locale: string, ms: number) {
  if (zone === 'Asia/Shanghai') return zoneLabel(zone, locale);
  const offset = zoneOffset(ms, zone) / 60_000;
  const digits = Math.abs(offset);
  const hours = String(Math.floor(digits / 60)).padStart(2, '0');
  const minutes = String(digits % 60).padStart(2, '0');
  const name = new Intl.DateTimeFormat(locale, {
    timeZone: zone,
    timeZoneName: 'long',
  })
    .formatToParts(ms)
    .find((p) => p.type === 'timeZoneName')?.value;
  return `${name || zone} UTC${offset < 0 ? '-' : '+'}${hours}:${minutes}`;
}

/** 下一业务日开始是含末日授权的失效边界。 */
function dayBoundary(day: string, zone: string): bigint | undefined {
  const date = new Date(`${day}T00:00:00Z`);
  if (!validDay(day)) return;
  date.setUTCDate(date.getUTCDate() + 1);
  const value = zonedInstant(
    `${date.toISOString().slice(0, 10)}T00:00:00`,
    zone,
  );
  const parts = instantParts(value);
  return parts ? parts.base + parts.fraction : undefined;
}

/** 计算单行期限与业务日中最早的相对重核点。 */
function rowExpiry(
  row: ExpiryRow,
  evaluated: bigint,
  zone: string,
): ExpiryResult {
  // 业务日期首尾均含；未来才开始的行不属于当前范围。
  if (
    row.dateFrom &&
    (!validDay(row.dateFrom) ||
      row.dateFrom >
        wallTime(
          new Date(Number(evaluated / NANOS_PER_MS)).toISOString(),
          zone,
        ).slice(0, 10))
  )
    return { delay: 0, invalid: true };
  const until = instantParts(row.until);
  // 缺失授权截止时不能沿用业务日替代，更不能视为永久有效。
  if (!until) return { delay: 0, invalid: true };
  const end = until.base + until.fraction;
  if (end <= evaluated) return { delay: 0, invalid: true };
  const boundary = row.dateTo ? dayBoundary(row.dateTo, zone) : undefined;
  if (row.dateTo && (boundary === undefined || boundary <= evaluated))
    return { delay: 0, invalid: true };
  // 双重边界取最早值，向下取整提前重读。
  const earliest = boundary !== undefined && boundary < end ? boundary : end;
  return {
    delay: Number((earliest - evaluated) / NANOS_PER_MS),
    invalid: false,
  };
}

/** 只按同次服务端判定时刻计算相对剩余时间。 */
export function scopeExpiry(
  rows: ExpiryRow[],
  context: Context | undefined,
): ExpiryResult {
  const evaluated = instantParts(context?.evaluatedAt);
  const zone = context?.timeZone;
  if (contextIssue(context) || !evaluated || !zone)
    return { delay: 0, invalid: true };
  const start = evaluated.base + evaluated.fraction;
  const results = rows.map((row) => rowExpiry(row, start, zone));
  if (results.some((result) => result.invalid))
    return { delay: 0, invalid: true };
  const delays = results.flatMap((result) =>
    result.delay === undefined ? [] : [result.delay],
  );
  return delays.length > 0
    ? { delay: Math.min(...delays), invalid: false }
    : { invalid: false };
}
