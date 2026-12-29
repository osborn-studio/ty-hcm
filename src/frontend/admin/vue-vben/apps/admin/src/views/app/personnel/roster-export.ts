// 导出选列、预览和领取均只接受服务端本次核准的内容。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import type { DailyQuery, DailyResult, DailyRow } from './roster-daily';

import { baseColumns, dailyPage } from './roster-daily';

type Roster = PersonnelGroups['roster'];
export type ExportReply = Partial<PersonnelResult<Roster['ExportDaily']>>;
type ReadPage = (query: DailyQuery) => Promise<DailyResult>;

// 首批允许列的固定顺序，手机号必须有明确的导出授权。
export function exportFields(allowed: string[] = []) {
  return [...baseColumns, 'phone'].filter((field) => allowed.includes(field));
}

// 只保留本页可展示的公司与工号，两者均无权则不产生占位行。
function previewRow(row: DailyRow) {
  const company = row.fields?.company ? row.names?.company : undefined;
  const staffNo = row.fields?.staffNo;
  return company || staffNo ? [{ company, staffNo }] : [];
}

// 统计字段覆盖范围，不在本地保留原始人员数据。
function coverage(rows: DailyRow[], counts: Map<string, number>) {
  for (const row of rows) {
    for (const field of Object.keys(row.fields ?? {})) {
      counts.set(field, (counts.get(field) ?? 0) + 1);
    }
  }
}

// 使用原始页容量和快照，任一页失效都放弃整份预览。
export async function exportPreview(query: DailyQuery, read: ReadPage) {
  if (!query.snapshot || !query.size)
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  const rows: ReturnType<typeof previewRow> = [];
  const counts = new Map<string, number>();
  let page = 1,
    total = 0;
  do {
    const result = dailyPage(await read({ ...query, page }), query.snapshot);
    total = result.total;
    rows.push(...result.items.flatMap(previewRow));
    coverage(result.items, counts);
    page++;
  } while ((page - 1) * query.size < total);
  const partial = baseColumns.filter(
    (key) => counts.has(key) && counts.get(key) !== total,
  );
  return { rows, partial };
}

// 资格、时限和签发信息都完整时才允许再次查验。
export function exportState(row: ExportReply, allowed: boolean, now: number) {
  const expires = Date.parse(row.expiresAt ?? '');
  if (row.state === 'EXPIRED' || expires <= now) return 'expired';
  if (row.state === 'FAILED') return 'failed';
  if (!allowed || row.state === 'DENIED') return 'denied';
  if (row.state !== 'COMPLETED') return 'generating';
  return Number.isFinite(expires) &&
    row.batchId &&
    row.version &&
    row.digest &&
    row.requestId
    ? 'ready'
    : 'denied';
}

// 进度回执变化时拒绝领取，禁止拿旧文件凭据再次尝试。
export function exportTicket(previous: ExportReply, fresh: ExportReply) {
  const { requestId, batchId, version, digest } = fresh;
  if (
    !requestId ||
    !batchId ||
    !version ||
    !digest ||
    previous.requestId !== requestId ||
    previous.batchId !== batchId ||
    previous.version !== version ||
    previous.digest !== digest
  )
    throw Object.assign(new Error('PER_FORBIDDEN'), { code: 403 });
  return { requestId, batchId, version, digest };
}

// 生成前按白名单与当前可用列再核对一次，部分授权不能写空列。
export function exportInput(
  query: DailyQuery,
  fields: string[],
  allowed: string[],
  partial: string[],
) {
  const options = exportFields(allowed);
  if (
    !query.snapshot ||
    !fields.length ||
    fields.some((key) => !options.includes(key) || partial.includes(key))
  )
    throw Object.assign(new Error('PER_INVALID'), { code: 400 });
  return { ...query, fields: [...fields] };
}

// 领取与导出分别授权，每次点击都向后端核对版本与当前范围。
export async function readExport(
  row: ExportReply,
  allowed: boolean,
  api: {
    progress: (query: { requestId: string }) => Promise<ExportReply>; // 领取前回查
    download: (
      query: ReturnType<typeof exportTicket>,
    ) => Promise<{ content?: string }>; // 受控原文件
  },
) {
  if (!row.requestId || exportState(row, allowed, Date.now()) !== 'ready')
    throw Object.assign(new Error('PER_FORBIDDEN'), { code: 403 });
  const fresh = await api.progress({ requestId: row.requestId });
  if (exportState(fresh, allowed, Date.now()) !== 'ready')
    throw Object.assign(new Error('PER_FORBIDDEN'), { code: 403 });
  return api.download(exportTicket(row, fresh));
}

// 文件生成和失效时刻按公司时区显示到分钟，不接受无时区输入。
export function exportTime(value?: string, timeZone?: string) {
  if (!value || !timeZone || !/(?:Z|[+-]\d\d:\d\d)$/.test(value)) return '—';
  const at = Date.parse(value);
  if (!Number.isFinite(at)) return '—';
  return new Intl.DateTimeFormat('sv-SE', {
    timeZone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
  }).format(at);
}
