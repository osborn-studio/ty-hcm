// 人员业务仅使用平台已有的认证传输与已选账会话。
import type {
  hcmservicev1_PersonnelCapability as Capability,
  EnterprisePersonnel,
} from '../generated/hcm/admin/service/v1';

// 任一已获权对象到期均需重新核权，不能沿用数据至最后一个对象到期。
export function rosterDeadline(items: Capability[] = [], now = Date.now()) {
  if (incompleteRoster(items)) return 0;
  let first = 0;
  // 每一项独立完整匹配，不拼接条件。
  for (const row of items) {
    if (row.action !== 'roster') continue;
    const end = Date.parse(row.until ?? '');
    if (end > now && (!first || end < first)) first = end;
  }
  return first;
}

// 已有登录和选账校验必须发生在每次传输前。
export function createPersonnelApi(
  client: EnterprisePersonnel,
  ready: () => boolean,
) {
  return {
    ...readMethods(client, ready),
    // GET 不附加查询参数。
    async PersonnelCapabilities() {
      if (!ready())
        throw Object.assign(new Error('PER_FORBIDDEN'), { code: 403 });
      return client.PersonnelCapabilities({});
    },
  };
}

// 未传字段由生成层保留为空，仅开放只读条件。
type WireQuery =
  import('../generated/hcm/admin/service/v1').hcmservicev1_PersonnelRosterQuery;
const columns = [
  'day',
  'month',
  'page',
  'size',
  'view',
  'grain',
  'staffNo',
  'snapshot',
  'descending',
] as const;
const allowed = new Set<string>(columns);
export type RosterQuery = Partial<Pick<WireQuery, (typeof columns)[number]>>;
// 详情只接受当前快照中的行键。
export interface RosterTarget {
  key: string; // 行键
  query: RosterQuery; // 原始条件
}

// 传输前拒绝额外身份或筛选，保留序列化缺省值。
function checkQuery(query: RosterQuery, ready: () => boolean) {
  if (!ready()) throw Object.assign(new Error('PER_FORBIDDEN'), { code: 403 });
  if (Object.keys(query).some((key) => !allowed.has(key))) invalidRequest();
  validateQuery(query);
  return query as WireQuery;
}

// 固定错误不含用户原文。
function invalidRequest(): never {
  throw Object.assign(new Error('PER_INVALID'), { code: 400 });
}

// 明确分开列表和详情输入，不透传额外参数。
function readMethods(client: EnterprisePersonnel, ready: () => boolean) {
  return {
    // 按原条件发起名单查询。
    async PersonnelRoster(query: RosterQuery) {
      return client.PersonnelRoster(checkQuery(query, ready));
    },
    // 无快照不发出详情读取。
    async PersonnelDetail({ key, query }: RosterTarget) {
      if (!key?.trim() || !query?.snapshot?.trim()) invalidRequest();
      return client.PersonnelDetail({ key, query: checkQuery(query, ready) });
    },
  };
}

// 仅保留可显示的分类，不把请求、响应正文和凭据交给视图。
export function personnelFailure(error: unknown) {
  if (!error || typeof error !== 'object') return 'network';
  // 切账导致的取消不显示为网络故障。
  if ('name' in error && error.name === 'AbortError') return 'cancelled';
  if ('__handledByAuthInterceptor' in error) return 401;
  if (!('code' in error) || typeof error.code !== 'number') return 'network';
  // 未登记的服务异常合并为暂不可用。
  return [400, 401, 403, 404, 409, 413, 429].includes(error.code)
    ? error.code
    : 503;
}

// 分页、粒度及期间相互约束，后续页必须带首页快照。
function validateQuery({
  page = 0,
  size = 0,
  snapshot,
  day,
  month,
  view,
  grain,
}: RosterQuery) {
  if (
    !Number.isSafeInteger(page) ||
    page < 1 ||
    !Number.isInteger(size) ||
    size < 1 ||
    size > 100
  )
    invalidRequest();
  if (page > 1 && !snapshot?.trim()) invalidRequest();
  // 后端允许的视图与聚合口径。
  if (
    view !== undefined &&
    !['ACTIVE', 'EXITED', 'HISTORY', 'PENDING'].includes(view)
  )
    invalidRequest();
  if (
    grain !== undefined &&
    !['EMPLOYMENT', 'PERSON', 'SEGMENT'].includes(grain)
  )
    invalidRequest();
  if (Boolean(day) === Boolean(month)) invalidRequest();
}

// 能力行结构损坏时，不能仅使用其他完整行延长旧范围。
export function incompleteRoster(items: Capability[] = []) {
  if (!Array.isArray(items)) return true;
  return items.some((row) => {
    if (typeof row?.action !== 'string' || !row.action.trim()) return true;
    if (row.action !== 'roster') return false;
    if (typeof row.objectId !== 'string' || !row.objectId.trim()) return true;
    // 仅认可带时区的完整时刻。
    return (
      typeof row.until !== 'string' ||
      !validBusinessDay(row.until.slice(0, 10)) ||
      Number(row.until.slice(11, 13)) > 23 ||
      !/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)$/.test(
        row.until,
      ) ||
      !Number.isFinite(Date.parse(row.until))
    );
  });
}

// 日期不得由 Date.parse 自动进位，截止时刻使用传入时区而非本地时区。
export function validBusinessDay(value: string) {
  if (!/^[1-9]\d{3}-(?:0[1-9]|1[0-2])-\d{2}$/.test(value)) return false;
  const day = Number(value.slice(8));
  const last = new Date(
    Date.UTC(Number(value.slice(0, 4)), Number(value.slice(5, 7)), 0),
  ).getUTCDate();
  return day > 0 && day <= last;
}
