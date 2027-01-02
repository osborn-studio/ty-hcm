// 单次办理的重试与回查，不持久化草稿、请求或回执。
import { $t } from '@vben/locales';

import { personnelGuard } from '../../stores/personnel';
import { personnelFailure } from './personnel';

interface Ticket {
  requestId: string; // 本次操作标识
  content: string; // 同一页面内用于识别变化
  unknown: boolean; // 等待核对结果
}
type QueryResult<T> = { done: false } | { done: true; value: T };

// 只按实际 JSON 字段变化换号，数组顺序属于正文。
function contentKey(data: object) {
  return JSON.stringify(data, (_, value) => {
    if (!value || typeof value !== 'object' || Array.isArray(value))
      return value;
    return Object.fromEntries(
      Object.entries(value).sort(([a], [b]) => a.localeCompare(b)),
    );
  });
}

// 无回执时保留原号，结果未明不重发。
async function submit<R>(ticket: Ticket, send: () => Promise<R>) {
  try {
    return await send();
  } catch (error) {
    const kind = personnelFailure(error);
    ticket.unknown = kind === 'network' || kind === 503;
    throw error;
  }
}

// 只有原结果已查清才能开始其他动作。
async function lookup<R>(
  ticket: Ticket,
  read: (id: string) => Promise<QueryResult<R>>,
) {
  const result = await read(ticket.requestId);
  if (!result.done)
    throw Object.assign(new Error('PER_UNAVAILABLE'), { code: 503 });
  ticket.unknown = false;
  return result.value;
}

// 已知失败可按同一内容重试，未查清之前不换请求号。
function requestTicket(ticket: Ticket | undefined, input: object): Ticket {
  if (ticket?.unknown) return ticket;
  const content = contentKey(input);
  return ticket?.content === content
    ? ticket
    : { content, requestId: crypto.randomUUID(), unknown: false };
}

// 按动作持有实例，在原组件失权后禁止重用旧闭包。
export function personnelCommand<T extends object, R>(
  write: (input: { requestId: string } & T) => Promise<R>,
  read: (id: string) => Promise<QueryResult<R>>,
) {
  const check = personnelGuard();
  let ticket: Ticket | undefined;
  let pending: Promise<R> | undefined;
  // 并发点击只共享在途结果。
  return async (input: T) => {
    check();
    if (pending) return pending;
    ticket = requestTicket(ticket, input);
    const result = execute(ticket, input, { write, read });
    pending = checkedResult(result, check).finally(() => {
      pending = undefined;
    });
    return pending;
  };
}

// 只在写回成功结果前复核。鉴权失败由调用层清理并保留当次错误。
async function checkedResult<R>(result: Promise<R>, check: () => void) {
  const value = await result;
  check();
  return value;
}

// 新提交和回查使用同一标识。
function execute<T extends object, R>(
  ticket: Ticket,
  input: T,
  actions: {
    read: (id: string) => Promise<QueryResult<R>>; // 回查
    write: (input: { requestId: string } & T) => Promise<R>; // 提交
  },
) {
  if (ticket.unknown) return lookup(ticket, actions.read);
  return submit(ticket, () =>
    actions.write({ ...input, requestId: ticket.requestId }),
  );
}

// 列入掩码的字段必须由服务器允许且确有变化，空字符串与未填写分开。
export function personnelPatch<T extends object>(
  before: Partial<T>,
  after: T,
  allowed: readonly (keyof T)[],
) {
  const mask = [...new Set(allowed)].filter(
    (key) => after[key] !== undefined && !Object.is(before[key], after[key]),
  );
  const values: Partial<T> = {};
  for (const key of mask) values[key] = after[key];
  return { values, mask };
}

// 输入只能是服务端带时区时刻和企业时区。
export function companyDay(instant: string, timeZone: string) {
  if (!timeZone || !/(?:Z|[+-]\d{2}:\d{2})$/.test(instant))
    throw new RangeError('PER_INVALID');
  return new Intl.DateTimeFormat('sv-SE', {
    timeZone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).format(new Date(instant));
}

// 网络太慢，服务端没有收完就断开，这次没有办理。分类仍按结果未知，用原号再送一次不会重复。
export function slowNetwork(error: unknown) {
  return (
    !!error && typeof error === 'object' && Reflect.get(error, 'code') === 408
  );
}

// 只展示本地化词条，不拼入后端堆栈、原始文案或内部标识。
// 提交后没回音要先核对；只是读取时传 failed，直说没读到。
export function personnelMessage(
  error: unknown,
  silent: 'failed' | 'unknown' = 'unknown',
) {
  const code = personnelFailure(error);
  if (code === 'cancelled') return '';
  if (code === 403 || code === 404) return $t('personnel.denied');
  if (slowNetwork(error)) return $t('personnel.slow');
  // 服务端提供秒数时明确提示等待时间。
  if (code === 429) {
    const seconds = Number(
      error && typeof error === 'object' && Reflect.get(error, 'retryAfter'),
    );
    return Number.isSafeInteger(seconds) && seconds > 0
      ? $t('personnel.wait', { seconds })
      : $t('personnel.busy');
  }
  if (code === 'network' || code === 503) return $t(`personnel.${silent}`);
  return $t(`personnel.error${code}`);
}
