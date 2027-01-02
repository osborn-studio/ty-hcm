// 统一办理只提交明确变化的事项，账号、授权和目录版本彼此独立。
import type { Row } from '../../../directory/model';

import type { HcmAccount, HcmAccountImpact, HcmAdminStatus } from '#/api';
import type {
  hcmservicev1_UserEdit as UserEdit,
  hcmservicev1_UserEditImpact as UserEditImpact,
  hcmservicev1_UserEditor as UserEditor,
} from '#/api/generated/hcm/admin/service/v1';
import type {
  DirectoryChange,
  DirectoryItem,
} from '#/api/generated/hcm/identity/service/v1';

import { availableActions } from '#/views/hcm/accounts/account-form';
import { localTime } from '#/views/hcm/allocations/scope-form';

import { trimReason } from '../../../access/reason';
import { verifiedImpact } from '../../../permission/role/scope-label';
import { contextIssue } from '../../../permission/role/scope-time';
import { type AllocationDraft, scopeFields, scopeProblem } from './user-scope';

type Snapshot = {
  account?: Partial<HcmAccount>; // 受管账号
  administrator?: Partial<HcmAdminStatus>; // 服务端允许的办理窗口
  bindings?: object[]; // 对应过的员工，有过就不算首次
  context?: UserEditor['context']; // 同次已获权账套时间
  guardVersion?: string; // 当前授权版本
};
type Impact = {
  identity?: Partial<HcmAccountImpact>;
} & Omit<Partial<UserEditImpact>, 'identity'>;
export type Intent = ReturnType<typeof initialIntent>;

// 选择账套后，用户维护与人事管理资格同时有效才加载敏感详情。
export function editorAllowed(codes: string[]) {
  return (
    !codes.includes('hcm:books:required') &&
    [
      'hcm:books:enabled',
      'directory:user:read',
      'directory:user:write',
      'hcm:account:manage',
    ].every((key) => codes.includes(key))
  );
}

// 仅选账版用户候选要求后端按当前业务时刻筛选有效岗位，岗位目录保留完整历史。
export function positionQuery(kind: string, link: string, books: boolean) {
  return books && kind === 'user' && link === 'position'
    ? { all: true, status: 'ON' }
    : { all: true };
}

// 新建不应返回任一既有账号。切换目标后不接受旧响应。
export function matchesEditor(view: Snapshot, row: Row) {
  if (!view.guardVersion) return false;
  return row.id
    ? view.account?.id === row.id && Boolean(view.account.version)
    : !view.account?.id;
}

// 仅显式操作进入预览，清空字段不触发解绑或撤权。
export function initialIntent() {
  return {
    identity: '',
    personKey: '',
    admin: '',
    from: '',
    until: '',
    reason: '',
    freshRoles: undefined as number[] | undefined,
    allocations: [] as AllocationDraft[],
  };
}
export function hasIntent(input: Intent) {
  return Boolean(input.identity || input.admin || input.allocations.length > 0);
}

// 选账版里只有两种情形还能直接对应，其余首次对应和换人都要另一位系统管理员核对。
// first 是首任管理员第一次对上本人，sole 是给授权目录已登记的账号对上登记的人。最终由服务端判断。
export function directLink(view: Snapshot): '' | 'first' | 'sole' {
  const { account: row, administrator: admin, bindings } = view;
  const used = !!row?.personKey || !!bindings?.length;
  if (row?.status !== 'NORMAL' || used) return '';
  if (!admin?.self) return admin?.personKey ? 'sole' : '';
  const clean = Number(row.assignments ?? 0) <= 1;
  return admin.windows?.length && clean ? 'first' : '';
}

// 授权目录登记的是谁就只能对上谁，不能改选。
export function listedPerson(view: Snapshot) {
  return directLink(view) === 'sole'
    ? (view.administrator?.personKey ?? '')
    : '';
}

// 直接对应时选的人要和现在的不同。人已经固定的，只能是登记的那位。
function personFits(view: Snapshot, personKey: string) {
  const listed = listedPerson(view);
  if (!personKey || personKey === view.account?.personKey) return false;
  return !listed || personKey === listed;
}

// 开户时不能同时选人。已建账号按回读状态决定可办理动作，换人一律另外提交。
export function identityActions(view: Snapshot): string[] {
  const row = view.account;
  if (!row) return [];
  const direct = !!directLink(view);
  return availableActions(row.status, Boolean(row.personKey), true).filter(
    (action) => action !== 'REBIND' && (action !== 'BIND' || direct),
  );
}
export function needsPerson(action: string) {
  return action === 'BIND' || action === 'REBIND';
}

// 预约时间以服务器核准的管理截止为上限，默认截止不丢失秒以下精度。
function adminWindow(view: Snapshot, input: Intent) {
  const now = Date.now();
  const begin = input.from ? Date.parse(input.from) : now;
  if (!(begin >= now)) return;
  const from = input.from ? new Date(begin).toISOString() : undefined;
  if (input.admin !== 'ADD') return { from, until: undefined };
  const limit = view.administrator?.ceilingUntil;
  const end = input.until === localTime(limit) ? limit : input.until;
  if (
    !limit ||
    !end ||
    !(Date.parse(end) > begin && Date.parse(end) <= Date.parse(limit))
  )
    return;
  return { from, until: end === limit ? end : new Date(end).toISOString() };
}

// 不能用绑定或变更账号身份替代管理人交接。
function adminIssue(view: Snapshot, input: Intent) {
  const a = view.administrator;
  if (input.identity) return 'combineError';
  if (
    !a?.actions?.includes(input.admin) ||
    a.self ||
    a.userId !== view.account?.id ||
    a.guardVersion !== view.guardVersion
  )
    return 'adminError';
  if (!adminWindow(view, input)) return 'timeError';
}

// 整单原因严格保留原始边界，按 Unicode 码点校验且拒绝空字符。
function validReason(value: string) {
  return (
    trimReason(value) === value &&
    value.length > 0 &&
    !value.includes('\u0000') &&
    [...value].length <= 500
  );
}

// 人员必须从当前可见目录选择。换绑须指向另一名核准人员。
export function editorIssue(view: Snapshot, input: Intent) {
  if (!validReason(input.reason)) return 'reasonError';
  if (input.admin) {
    const adminError = adminIssue(view, input);
    if (adminError) return adminError;
  }
  for (const draft of input.allocations) {
    if (
      draft.action === 'ASSIGN' &&
      contextIssue(view.context, draft.view.context)
    )
      return 'timeZone';
    const issue = scopeProblem(draft, view.guardVersion);
    if (issue) return issue;
  }
  if (input.identity && !identityActions(view).includes(input.identity))
    return 'invalid';
  if (needsPerson(input.identity) && !personFits(view, input.personKey))
    return 'personError';
}

// 身份或管理变更没有同步资料时，保留显式空掩码和原对象版本。
function anchor(row: Row, directory?: DirectoryChange): DirectoryChange {
  return {
    ...(directory ?? {
      id: row.id,
      expectedVersion: row.version,
      data: {} as DirectoryItem,
      updateMask: [],
    }),
    requestKey: crypto.randomUUID(),
  };
}

// 身份变更仅使用重新选择的通用角色，同笔业务分配不重复写入目录 roleIds。
function roleChanges(row: Row, input: Intent, directory: DirectoryChange) {
  const fresh = needsPerson(input.identity);
  const before = fresh ? [] : (row.roleIds ?? []);
  const covered = new Set(input.allocations.map(({ view }) => view.roleId));
  const values =
    fresh && (row.id || input.freshRoles)
      ? input.freshRoles
      : directory.data?.roleIds;
  const selected = (values ?? before).filter((id) => !covered.has(id));
  const ids = [...selected, ...before.filter((id) => covered.has(id))];
  const changed =
    ids.length !== before.length || before.some((id) => !ids.includes(id));
  const data = { ...directory.data } as Partial<DirectoryItem>;
  if (changed) data.roleIds = selected;
  else delete data.roleIds;
  const updateMask = directory.updateMask?.filter(
    (field) => field !== 'roleIds',
  );
  if (row.id && changed) updateMask?.push('roleIds');
  return { ...directory, data: data as DirectoryItem, updateMask };
}

// 预览只组装一次，后续重试与确认使用同一密文和请求标识。
export function editorChange(
  view: Snapshot,
  input: Intent,
  row: Row,
  change?: DirectoryChange,
): UserEdit {
  const directory = roleChanges(row, input, anchor(row, change));
  const guardVersion = view.guardVersion;
  // 整单已经严格校验，不再用 JS trim 误删正文。
  const reason = input.reason;
  const common = {
    guardVersion,
    reason,
    userId: row.id,
    requestKey: directory.requestKey,
  };
  const window = adminWindow(view, input);
  return {
    directory,
    guardVersion,
    reason,
    accountVersion: view.account?.version,
    identityAction: input.identity || undefined,
    personKey: needsPerson(input.identity) ? input.personKey : undefined,
    administrator:
      input.admin && window
        ? { ...common, action: input.admin, ...window }
        : undefined,
    allocations: input.allocations.map((item) => ({
      ...scopeFields(item),
      ...common,
    })),
  };
}

// 结构化成员核对只按稳定角色键匹配，不使用服务端数组下标。
function validMemberReviews(
  command: UserEdit,
  scopes: NonNullable<Impact['allocations']>,
  drafts: AllocationDraft[],
) {
  const requests = command.allocations ?? [];
  if (new Set(requests.map((row) => row.roleId)).size !== requests.length)
    return false;
  return requests.every((allocation) => {
    const matches = drafts.filter(
      (draft) => draft.view.roleId === allocation.roleId,
    );
    const draft = matches.length === 1 ? matches[0] : undefined;
    const related = scopes.filter(
      (scope) => scope.review?.roleId === allocation.roleId,
    );
    const scope = related[0];
    if (!draft || !scope || related.length !== 1) return false;
    // 换绑仅能使用上限目录，目标账号仍来自封存请求。
    const fresh =
      needsPerson(command.identityAction ?? '') && !draft.view.userId;
    const source = fresh ? { ...allocation, userId: 0 } : allocation;
    return verifiedImpact(source, scope, draft.view);
  });
}

// 单项影响不签发独立票据。核对总版本、原动作和影响项数再允许整笔确认。
export function validReview(
  command: UserEdit,
  impact: Impact,
  drafts?: AllocationDraft[],
) {
  const identity = impact.identity;
  if (!command.guardVersion || impact.guardVersion !== command.guardVersion)
    return false;
  if (
    command.identityAction !== identity?.action ||
    command.administrator?.action !== impact.administrator?.action
  )
    return false;
  if (
    identity &&
    ![identity.assignments, identity.delegations].every((n) =>
      /^\d+$/u.test(n ?? ''),
    )
  )
    return false;
  const scopes = impact.allocations ?? [];
  if (scopes.length !== (command.allocations?.length ?? 0)) return false;
  const countsValid = scopes.every((scope) =>
    [scope.members, scope.rules, scope.tasks].every((count) =>
      /^\d+$/u.test(count ?? ''),
    ),
  );
  return countsValid && validMemberReviews(command, scopes, drafts ?? []);
}
