// 发起、草稿和修改用工安排共用的填写内容和业务检查。
import type { PersonnelGroups, PersonnelResult } from '#/api';

// 输入类型来自现有入职接口，所有业务标识保留文本。
type Calls = PersonnelGroups['entry'];
type Page = PersonnelResult<Calls['ListEntryPosts']>;
export type Post = Partial<NonNullable<Page['items']>[number]>;
export type PayGroup = Partial<NonNullable<Page['groups']>[number]>;
export type Draft = PersonnelResult<Calls['ReadEntryPageDraft']>;
type Content = NonNullable<Draft['content']>;
type Terms = NonNullable<Content['terms']>;
export type Values = Partial<Omit<Content, 'terms'> & Terms>;
export type Field = keyof Values;
export type Detail = PersonnelResult<
  PersonnelGroups['verify']['ReadEntryVerification']
>;

// 内容只含契约字段，没有选择的项不传。
function employmentTerms(data: Values): Terms {
  const { company, store, position, start } = data;
  const { employment, supervisor, payGroup, seat } = data;
  return {
    company,
    store,
    position,
    start,
    employment,
    supervisor,
    payGroup,
    seat,
    amount: data.amount?.trim() || undefined,
    exemptReason: seat === 'EXEMPT' ? data.exemptReason?.trim() : undefined,
    probationEnd: data.probationEnd || undefined,
    noProbation: data.noProbation || undefined,
  };
}

// 原工作由名册或已存草稿提供，代录原因只在 HR 代录时发送。
export function issueContent(
  data: Values,
  rehireEmploymentNo?: string,
): Content {
  const terms = employmentTerms(data);
  const proxy = data.mode === 'PROXY';
  return {
    terms,
    rehireEmploymentNo,
    name: data.name?.trim() || undefined,
    login: data.login?.trim() || undefined,
    mode: data.mode,
    proxyKind: proxy ? data.proxyKind : undefined,
    proxyDetail: proxy ? data.proxyDetail?.trim() || undefined : undefined,
  };
}

// 岗位允许并且属于首批列明的劳务。
export function canExempt(data: Values, post?: Post) {
  return data.employment === 'LABOR' && post?.canExempt === true;
}

// 不足只在占编制时提醒，不妨碍发给员工。
export function hasShortage(data: Values, post?: Post) {
  return data.seat === 'COUNT' && post?.free !== undefined && post.free <= 0;
}

// 一并保留建议与手选人员，去除重复。
export function supervisors(post?: Post) {
  const keys = [...(post?.suggested ?? []), ...(post?.candidates ?? [])];
  if (post?.supervisor) keys.push(post.supervisor);
  return [...new Set(keys)];
}

// 工资组必须提供计薪单位，未识别的单位不直接展示。
export function groupUnit(group?: PayGroup) {
  const units: Record<string, string> = {
    MONTH: 'month',
    HOUR: 'hour',
    DAY: 'day',
  };
  return units[group?.unit ?? ''];
}

// 不使用浮点数，最多九位整数和两位小数。
export function salaryValid(raw?: string) {
  const value = raw?.trim() ?? '';
  return (
    /^(?:0|[1-9]\d{0,8})(?:\.\d{1,2})?$/.test(value) && /[1-9]/.test(value)
  );
}

// 日期控件统一输出 YYYY-MM-DD，按日历顺序比较。
function trialInvalid(data: Values) {
  if (
    data.probationEnd &&
    (data.noProbation || data.probationEnd < (data.start ?? ''))
  )
    return true;
  return (
    data.employment === 'FULL_TIME' && !data.noProbation && !data.probationEnd
  );
}

// 与内置必填校验配合，生成顶部跳转列表。
export function checkTerms(data: Values, post?: Post, group?: PayGroup) {
  const required: Field[] = ['company', 'start', 'store', 'employment', 'seat'];
  const errors = required.filter((field) => !data[field]);
  if (!post?.position || data.position !== post.position)
    errors.push('position');
  if (!supervisors(post).includes(data.supervisor ?? ''))
    errors.push('supervisor');
  if (trialInvalid(data)) errors.push('probationEnd');
  // 资格、原因分别提示。
  if (data.seat === 'EXEMPT') {
    if (!canExempt(data, post)) errors.push('seat');
    if (!data.exemptReason?.trim()) errors.push('exemptReason');
  }
  // 不允许空单位或失效的组。
  if (!groupUnit(group) || data.payGroup !== group?.group)
    errors.push('payGroup');
  if (!salaryValid(data.amount)) errors.push('amount');
  return errors;
}

// 核对账号仅显示本次登记允许的四类结果。
export function loginHint(state?: string) {
  const hints: Record<string, string> = {
    TAKEN: 'taken',
    DISABLED: 'disabled',
    NONE: 'activate',
    EXISTING: 'existing',
  };
  return hints[state ?? ''] ?? 'checkFirst';
}

// 后端只在名单由本人送交时给出这一句，其余仍走通用转办提示。
const OPENING_WAIT =
  '该员工在你送交的在职名单里，还在等另一位 HR 核对。核对有结果后再发起入职。';

// 只从后端固定的获权冲突文案取原单定位，不展示原异常。
export function issueFailure(error: unknown): {
  caseId?: string;
  hint: string;
} {
  const { reason, message } = error as { message?: string; reason?: string };
  if (reason === 'PER_LOGIN_CONFLICT') return { hint: 'taken' };
  if (reason === 'PER_ENTRY_COMPANY_CHANGE') return { hint: 'companyLocked' };
  if (reason === 'PER_CONFLICT') {
    if (message === '请联系有权限的 HR 办理') return { hint: 'contact' };
    if (message === OPENING_WAIT) return { hint: 'openingWait' };
    const id = /^该员工在本公司已有在办入职单 (\d+)，请先核对原单。$/.exec(
      message ?? '',
    )?.[1];
    if (id) return { hint: 'duplicate', caseId: id };
  }
  return { hint: 'conflict' };
}
