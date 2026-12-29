// 工作台的分页、授权动作、身份证照回执与审批命令。
import type { PersonnelGroups, PersonnelResult } from '#/api';

type Approval = PersonnelGroups['approval'];
type WorkDesk = PersonnelResult<Approval['PersonnelApprovalDesk']>;
export type Tab = 'handled' | 'mine' | 'pending';
export type Ticket = {
  kind?: string; // 服务端单据类型
  objectId?: string; // 在职名单当前可用范围
  personId?: string; // 核卡本人定位
  revisionId?: string; // 合并核对使用当前修订定位
} & Partial<NonNullable<WorkDesk['items']>[number]>;
export type Entry = Partial<
  PersonnelResult<PersonnelGroups['verify']['ReadEntryVerification']>
>;
type Original = Partial<NonNullable<Entry['originals']>[number]>;
type DeskResponse = {
  items?: Ticket[]; // 当前页
  openingObjects?: string[]; // 核对名单入口
  stores?: Record<string, string>; // 当前账套可选门店
} & Pick<Partial<WorkDesk>, 'snapshot' | 'total' | 'zone'>;
export interface Decision {
  action: string; // 本次动作
  reason?: string; // 退回理由
  requestId: string; // 同一提交沿用
}

// 可选门店来自本次授权范围。
export function storeChoices(stores: Record<string, string> = {}) {
  return Object.entries(stores).map(([value, label]) => ({ value, label }));
}

// 保留原始文本，空条件不入参。
function input(value: unknown) {
  return typeof value === 'string' ? value.trim() || undefined : undefined;
}

// 搜索和首页刷新均换快照。
export function deskQuery(
  tab: Tab,
  filters: Record<string, unknown>,
  paging: { page: number; pageSize: number },
  snapshot?: string,
) {
  const dates = Array.isArray(filters.dates) ? filters.dates : [];
  return {
    tab,
    ...paging,
    snapshot: paging.page > 1 ? snapshot : undefined,
    keyword: input(filters.keyword),
    matter: input(filters.matter),
    storeId: input(filters.storeId),
    from: input(dates[0]),
    to: input(dates[1]),
  };
}

// 组件销毁或失权，立即作废晚到的列表。
export function deskPage() {
  let epoch = 0;
  return {
    snapshot: undefined as string | undefined, // 当页快照
    clear() {
      epoch++;
      this.snapshot = undefined;
    },
    // 只接受本次人事服务返回的单据。
    async read(
      load: () => Promise<DeskResponse>,
      accept?: (page: DeskResponse) => void,
    ) {
      const turn = ++epoch;
      const page = await load();
      if (turn !== epoch) return { items: [], total: 0 };
      this.snapshot = page.snapshot;
      accept?.(page);
      const items = page.items?.filter((row) => row.business === 'PER') ?? [];
      return { items, total: Number(page.total ?? 0) };
    },
  };
}

// 只按当前菜单展示服务端允许的动作，不以登录角色推算。
export function commands(tab: Tab, row: Ticket, ready: boolean) {
  const allowed = {
    mine: ['WITHDRAW'],
    pending: ['RETURN', 'APPROVE'],
    handled: [] as string[],
  }[tab];
  return allowed.filter(
    (action) =>
      row.actions?.includes(action) && (action !== 'APPROVE' || ready),
  );
}

// 保留修订、代次与版本语义。
export function target(row: Ticket) {
  if (!row.caseId || !row.version || !row.revision)
    throw Object.assign(new Error('PER_INVALID'), { code: 400 });
  return {
    caseId: row.caseId,
    expectedVersion: row.version,
    revisionNo: String(row.revision),
  };
}

// 不缓存预览依据，每次提交重验当前动作。
export async function change(
  api: Pick<Approval, 'ChangePersonnelApproval' | 'PreviewPersonnelApproval'>,
  row: Ticket,
  decision: Decision,
) {
  if (!row.actions?.includes(decision.action))
    throw Object.assign(new Error('PER_FORBIDDEN'), { code: 403 });
  const { requestId, ...details } = decision;
  const request = { ...target(row), generation: row.generation, ...details };
  const { proof } = await api.PreviewPersonnelApproval(request);
  if (!proof) throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  return api.ChangePersonnelApproval({ ...request, requestId, proof });
}

// 仅开放身份证件，不将附件或银行卡带入审批照片区。
function isIdentity(file: Original) {
  return ['ID_BACK', 'ID_BOTH', 'ID_FRONT', 'ID_INFO'].includes(
    file.category ?? '',
  );
}

// 按实际定位逐份回执，不能用打开动作代替成功记录。
export function entryPhotos(
  originals: Original[],
  ack: PersonnelGroups['verify']['AckApprovalOriginal'],
) {
  const identities = originals.filter((file) => isIdentity(file));
  const confirmed = new Set<Original>();
  const files = identities
    .filter((file) => file.assetId && file.edition)
    .map((file) => {
      const ref = { assetId: file.assetId, edition: file.edition };
      // 公用画布成功绘制才调用。
      async function shown(readKey: string) {
        await ack({ ...ref, readKey });
        confirmed.add(file);
      }
      return { ref, category: file.category, shown };
    });
  return {
    files,
    ready: () => identities.length > 0 && confirmed.size === identities.length,
  };
}

// 仅摘取审批用途的字段，银行卡只显示已核验结论。
export function entryFields(data: Entry) {
  return {
    employeeName: data.employeeName,
    phone: data.phone,
    documentType: data.values?.['identity.kind'] ?? data.values?.documentType,
    documentNo: data.values?.['identity.number'] ?? data.values?.documentNo,
    mode: data.mode,
    confirmation: data.confirmation,
    handler: data.handler,
    proxyReason: data.proxyDetail || data.proxyReason,
    bankVerified: ['PASSED', 'VERIFIED', '已核验'].includes(
      data.bankVerification ?? '',
    ),
  };
}

// 按接口所给公司时区呈现，不使用浏览器时区。
export function deskTime(at?: string, zone?: string) {
  if (!at || !zone || !Number.isFinite(Date.parse(at))) return '';
  return new Intl.DateTimeFormat('sv-SE', {
    timeZone: zone,
    dateStyle: 'short',
    timeStyle: 'short',
  }).format(new Date(at));
}
