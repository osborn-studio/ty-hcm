// 图42至44表单检查，日期始终是公司日历的闭区间，最终依据由服务端重验。
import type { DailyRow } from '../personnel/roster-daily';
import type { Kind } from './list';

export interface Post {
  kind?: string; // 工作类别
  from?: string; // 开始日
  lastDay?: string; // 原止日，含当天
  names?: Record<string, string>; // 已获权名称
  fields?: Record<string, string>; // 岗位定位
  segmentNo?: string; // 办理依据
  parentSegment?: string; // 支援派出岗
  fte?: string; // 兼岗核准计量
}
export interface Group {
  group?: string; // 工资组
  name?: string; // 名称
  unit?: string; // 计薪单位
  currency?: string; // 币种
  policyKey?: string; // 选组政策
}

// 详情里工资默认遮住，有这一项就能填新工资，变更口径时须同时具备调薪动作。
export function payRule(
  kind: Kind,
  row: Pick<
    DailyRow,
    'actions' | 'currency' | 'masked' | 'salary' | 'salaryUnit'
  >,
  group?: Group,
) {
  const { salaryUnit: unit, currency, salary } = row;
  const changed = group && (group.currency !== currency || group.unit !== unit);
  const required =
    kind === 'PAY' ||
    Boolean(changed && ['RELATION', 'TRANSFER'].includes(kind));
  const visible = Boolean(
    required &&
      row.actions?.includes('pay_change') &&
      (salary || row.masked?.salary !== undefined) &&
      unit &&
      currency,
  );
  // 只有草稿再编辑另行读到的金额才能直接显示。
  return { required, visible, before: (visible && salary) || undefined };
}

// 不需要调薪时忽略残留值，需调薪且无权则拒绝整个请求。
export function amountFor(pay: ReturnType<typeof payRule>, value = '') {
  if (!pay.required) return {};
  if (
    !pay.visible ||
    !/^\d{1,9}(?:\.\d{1,2})?$/.test(value) ||
    !/[1-9]/.test(value)
  )
    throw Object.assign(new Error('PER_INVALID'), { code: 400 });
  return { amount: value };
}

// 选岗和选择办理类型共用公司当日有效范围，含起止两端。
export function activePosts(posts: Post[] = [], today?: string) {
  if (!today) return [];
  return posts.filter(
    (p) =>
      p.segmentNo &&
      (!p.from || p.from <= today) &&
      (!p.lastDay || p.lastDay >= today),
  );
}

// 已生效的原止日不能通过新申请延后。
export function datesFor(
  post: Post,
  day: string,
  today: string,
  jobEnd?: string,
) {
  if (day === post.lastDay) return 'sameEnd';
  if (post.lastDay && day > post.lastDay) return 'earlier';
  if (!today || day < today || (post.from && day < post.from))
    return 'tooEarly';
  if (jobEnd && day > jobEnd) return 'pastJob';
}

// 仅改金额不影响支援。结束兼岗只检查该岗派出的支援。
export function supportConflict(
  posts: Post[],
  kind: Kind,
  day: string,
  segment?: string,
) {
  if (!['END_PART', 'GRADE', 'RELATION', 'TRANSFER'].includes(kind)) return;
  return posts.find(
    (post) =>
      post.kind === 'SECONDMENT' &&
      (!post.from || post.from <= day) &&
      (!post.lastDay || post.lastDay >= day) &&
      (kind !== 'END_PART' || post.parentSegment === segment),
  );
}

// 按实际在岗期间取交集。送审以服务器完整历史核查为准。
export function overlaps(posts: Post[], day: string) {
  return posts
    .filter(
      (p) =>
        (p.kind === 'PRIMARY' || p.kind === 'PART_TIME') &&
        (!p.lastDay || p.lastDay >= day),
    )
    .map((p) => ({
      ...p,
      first: p.from && p.from > day ? p.from : day,
      last: p.lastDay,
    }));
}

export interface CheckPost {
  first?: string; // 涉及的日期
  last?: string; // 最后一天
  store?: string; // 门店
  position?: string; // 岗位
  shortage?: number; // 需补缺额
  change?: string; // 占用变化
}
export interface Checks {
  posts?: CheckPost[]; // 服务端已拆分的各岗各期间
  lockCheck?: string; // 锁期结论
  numberCheck?: string; // 号额结论
  conflicts?: string[]; // 获准的在办冲突说明
}

// 保留每行短缺的原始日期，不把零缺额误当资料不足。
export function problems(check: Checks) {
  const shortages = check.posts?.filter((p) => (p.shortage ?? 0) > 0) ?? [];
  const locked = check.lockCheck === '锁定期冲突';
  const unavailable = ['原工号待核', '工号待核', '新号不足'].includes(
    check.numberCheck ?? '',
  );
  const blocked = Boolean(
    locked || unavailable || shortages.length > 0 || check.conflicts?.length,
  );
  return { shortages, blocked };
}
