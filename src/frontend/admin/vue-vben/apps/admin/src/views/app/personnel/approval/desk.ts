// 工作台的分页、授权动作、身份证照回执与审批命令。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import { registration } from './registry';

type Approval = PersonnelGroups['approval'];
type WorkDesk = PersonnelResult<Approval['PersonnelApprovalDesk']>;
export type Tab = 'blocked' | 'handled' | 'mine' | 'pending';
export type Ticket = {
  blockedKind?: string; // 处置情形
  blockedReason?: string; // 当前可见的受阻原因
  documentKind?: string; // 处置的是整单还是本次改动
  kind?: string; // 服务端单据类型
  nextStep?: string; // 授权范围内的后续办理说明
  openingObjects?: string[]; // 在职名单当前所有获准入口
  personId?: string; // 核卡本人定位
  revisionId?: string; // 合并核对使用当前修订定位
} & Partial<NonNullable<WorkDesk['items']>[number]>;
export type Entry = Partial<
  PersonnelResult<PersonnelGroups['verify']['ReadEntryVerification']>
>;
type Original = Partial<NonNullable<Entry['originals']>[number]>;
export type DeskResponse = {
  blocked?: string; // 可处置的单据数
  canResolveBlocked?: boolean; // 是否显示受阻页签
  items?: Ticket[]; // 当前页
  openingObjects?: string[]; // 核对名单入口
  pending?: string; // 等我办的单据数
  selected?: Ticket; // 仅本页有权单据可自动展开
  stores?: Record<string, string>; // 当前账套可选门店
  tab?: Tab; // 链接核权后实际打开的页签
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

// 顶栏查找只带文字打开待办清单，别的清单和空白文字都当作没有。
export function linkedName(tab: Tab, query: { name?: unknown }) {
  return tab === 'pending' ? input(query.name) : undefined;
}

// 只调用人事工作台，保留服务端已经按业务隔离的完整页。
export function readDesk(
  api: Pick<Approval, 'PersonnelApprovalDesk'>,
  query: Parameters<Approval['PersonnelApprovalDesk']>[0],
) {
  return api.PersonnelApprovalDesk(query);
}

// 接收店只保留四项业务资料和办理命令所需定位。
function deskRow(row: Ticket): Ticket {
  // 仅经办人看到自己的获权受阻原因，接收确认仍用四列投影。
  if (row.requiredAction !== '确认接收' && row.mine && row.blockedReason)
    return { ...row, waiting: row.blockedReason, situation: row.nextStep };
  return row.requiredAction === '确认接收' ? receivingRow(row) : row;
}

// 接收确认不得补回经办人、意见或门店信息。
function receivingRow(row: Ticket): Ticket {
  return {
    employeeName: row.employeeName,
    staffNo: row.staffNo,
    effectiveOn: row.effectiveOn,
    positionName: row.positionName,
    kind: row.kind,
    title: row.title,
    requiredAction: row.requiredAction,
    caseId: row.caseId,
    version: row.version,
    revision: row.revision,
    generation: row.generation,
    actions: row.actions,
    step: row.step,
  };
}

// 组件销毁或失权，立即作废晚到的列表。
class DeskPage {
  private epoch = 0; // 受理顺序
  snapshot?: string; // 当前页面所属快照

  // 失权后停止接受旧响应。
  clear() {
    this.epoch++;
    this.snapshot = undefined;
  }

  // 计数和可见列用同一份回读。
  async read(
    load: () => Promise<DeskResponse>,
    accept?: (data: DeskResponse) => void,
  ) {
    const turn = ++this.epoch;
    const data = await load();
    if (turn !== this.epoch) return { items: [], total: 0 };
    this.snapshot = data.snapshot;
    const items = (data.items ?? []).map((row) => deskRow(row));
    accept?.({ ...data, items });
    return { items, total: Number(data.total ?? 0) };
  }
}

// 三个菜单独立保存本页快照。
export function deskPage() {
  return new DeskPage();
}

// 只按当前菜单展示服务端允许的动作，不以登录角色推算。
export function commands(tab: Tab, row: Ticket, ready: boolean) {
  const allowed = {
    mine: ['WITHDRAW'],
    pending: ['RETURN', 'APPROVE'],
    handled:
      row.executionVersion &&
      ['MERGE', 'SPLIT'].includes(registration(row)?.key ?? '')
        ? ['DISPATCH']
        : [],
    blocked: [] as string[], // 受阻面板独立处理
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
  // 合拆单按原执行指令版本办理。已办行没有当前审批代次。
  const version =
    decision.action === 'DISPATCH'
      ? { executionVersion: row.executionVersion }
      : { generation: row.generation };
  const request = { ...target(row), ...version, ...details };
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

// 只有资料页、合照，或身份证正反面两份齐全才能通过。
function complete(files: Original[]) {
  const kinds = new Set(files.map((item) => item.category));
  return (
    kinds.has('ID_INFO') ||
    kinds.has('ID_BOTH') ||
    (kinds.has('ID_FRONT') && kinds.has('ID_BACK'))
  );
}

// 按实际定位逐件回执。
export function entryPhotos(
  originals: Original[],
  ack: PersonnelGroups['verify']['AckApprovalOriginal'],
) {
  const identities = originals.filter((file) => isIdentity(file));
  const confirmed = new Set<Original>();
  const available = identities.filter((file) => file.assetId && file.edition);
  const files = available.map((file) => {
    const ref = { assetId: file.assetId, edition: file.edition };
    // 只登记服务端接受的回执。
    async function shown(readKey: string) {
      await ack({ ...ref, readKey });
      confirmed.add(file);
    }
    return { ref, category: file.category, shown };
  });
  const ready = () =>
    complete(identities) && confirmed.size === identities.length;
  return { files, ready };
}

// 仅摘取审批用途的字段，银行卡只显示已核验结论。
export function entryFields(data: Entry) {
  return {
    employeeName: data.employeeName,
    phone: data.phone,
    documentType: data.identityKind,
    documentNo: data.identityNumber,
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
