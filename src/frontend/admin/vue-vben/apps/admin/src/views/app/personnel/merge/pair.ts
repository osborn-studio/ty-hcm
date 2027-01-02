import type { DailyRow } from '../roster-daily';

// 以受控清单中的方向和原归属为准，展示工号与永久档案定位分开。
import type { PersonnelGroups, PersonnelResult } from '#/api';

export type Roster = PersonnelGroups['roster'];
type Inventory = PersonnelResult<Roster['InspectPersonnelRecordPair']>;
type History = NonNullable<Inventory['fromArchive']>;
// 清单分项直接沿用服务端类型，以免回传时补入空字段。
type Item = NonNullable<Inventory['items']>[number];
// 工作引用来自每一方的原工作清单。
export type Job = Partial<NonNullable<History['jobs']>[number]>;
type Archive = { jobs?: Job[] } & Partial<Omit<History, 'jobs'>>; // 单份档案
export type Pair = {
  fromArchive?: Archive; // 转出档案
  toArchive?: Archive; // 接收档案
} & Partial<Omit<Inventory, 'fromArchive' | 'toArchive'>>;
// 详情已包含永久档案号、门店、原合并修订和可续办的原稿。
export type RecordLine = DailyRow;
export type Mode = 'keepHere' | 'keepOther' | 'split';
export type Side = 'FROM' | 'TO';
export type Block =
  | 'cards'
  | 'manager'
  | 'merged'
  | 'newRecord'
  | 'numbers'
  | 'sameCompany';

// 拆回必须反向指向原单。不能按输入工号自行推算人员。
export function openInput(
  here: RecordLine,
  other: RecordLine,
  mode: Mode,
  text: string,
) {
  const reason = text.trim();
  const objectId = here.recordObjectId;
  const [fromNumber, toNumber] =
    mode === 'keepHere'
      ? [other.personNo, here.personNo]
      : [here.personNo, other.personNo];
  if (!fromNumber || !toNumber || fromNumber === toNumber) return;
  if (!objectId || !reason) return;
  const input = { fromNumber, toNumber, reason, objectId };
  if (mode !== 'split') return { ...input, kind: 'MERGE' };
  const mergeRevisionId = here.splitRevisions?.[toNumber];
  if (mergeRevisionId) return { ...input, kind: 'SPLIT', mergeRevisionId };
}

// 只按服务端给出的实际在职状态判断重叠，不按本机日期推算。
export function blocker(pair: Pair, reason?: Block) {
  if (reason || pair.kind !== 'MERGE') return reason;
  const companies = new Set(
    pair.fromArchive?.jobs
      ?.filter((job) => job.active)
      .map((job) => job.company),
  );
  if (
    pair.toArchive?.jobs?.some(
      (job) => job.active && job.company && companies.has(job.company),
    )
  )
    return 'sameCompany';
}

export interface Original {
  key: string; // 本次清单内的选择键
  side: Side; // 拆回归属
  staff?: string; // 原工号
  label?: string; // 办理记录名称
  job?: Job; // 工作记录
  account?: number; // 账号序号
}

// 留在本档的工作和账号也必须逐条核对。
function originalSide(side: Side, archive?: Archive): Original[] {
  const jobs = archive?.jobs ?? [];
  const staff =
    jobs.find((job) => job.active)?.staffNumber ?? jobs.at(-1)?.staffNumber;
  const records = jobs.map((job, i) => ({
    key: `${side}-job-${i}`,
    side,
    staff: job.staffNumber,
    job,
  }));
  const accounts = (archive?.activeBindings ?? []).map((_, i) => ({
    key: `${side}-account-${i}`,
    side,
    staff,
    account: i + 1,
  }));
  return [...records, ...accounts];
}

// 合并后换过工资卡才有的结论，只说明拆开后各用哪张，不含卡号。
export function cardResults(pair: Pair) {
  const cards = (pair.items ?? []).filter((item) => item.category === 'CARD');
  return cards.map((item) => {
    // 按档案定位取工号，优先显示在职工作的。
    const jobs =
      (item.recipient === pair.toNumber ? pair.toArchive : pair.fromArchive)
        ?.jobs ?? [];
    const job = jobs.find((row) => row.active) ?? jobs.at(-1);
    return { staff: job?.staffNumber, card: item.reference };
  });
}

// 只忽略已在原工作与有效账号中完整列出的同一条记录。
function represented(item: Item, archive?: Archive) {
  const { category, reference } = item;
  if (!reference) return true;
  if (category === 'EMPLOYMENT')
    return archive?.jobs?.some((job) => job.reference === reference);
  if (category === 'BINDING')
    return archive?.activeBindings?.includes(reference);
  return category !== 'SEGMENT';
}

// 撤销时 original 是拆回前的现根，recipient 才是合并前的原档。
function originalOwner(pair: Pair, item: Item) {
  if (!item.original || item.original !== pair.fromNumber) return;
  if (!item.recipient || item.recipient !== pair.toNumber) return;
  return pair.kind === 'SPLIT' ? 'TO' : 'FROM';
}

// 重复的工作和账号只核一次，任职段与已结束绑定单独核。
function additional(pair: Pair, item: Item, index: number): Original[] {
  const owner = originalOwner(pair, item);
  const side = owner ?? 'FROM';
  const archive = side === 'TO' ? pair.toArchive : pair.fromArchive;
  if (represented(item, owner && archive)) return [];
  const job = archive?.jobs?.[0];
  const staff = owner && (item.staffNumber || job?.staffNumber);
  return [
    {
      key: `extra-${index}`,
      side,
      staff,
      label: item.name,
      account: item.category === 'BINDING' ? index + 1 : undefined,
      job: item.validFrom ? item : undefined,
    },
  ];
}

// 不改变服务端分项的原排序。
export function originalRows(pair: Pair) {
  return [
    ...originalSide('FROM', pair.fromArchive),
    ...originalSide('TO', pair.toArchive),
    ...(pair.items ?? []).flatMap((item, i) => additional(pair, item, i)),
  ];
}

// 原属不符优先告知该行，不替经办人预选。
export function ownerProblem(
  rows: Original[],
  choices: Record<string, string>,
) {
  const wrong = rows.find(
    (row) => choices[row.key] && choices[row.key] !== row.side,
  );
  if (wrong) return { key: wrong.key, staff: wrong.staff };
  if (rows.length === 0 || rows.some((row) => !choices[row.key] || !row.staff))
    return { missing: true };
}

// 左右独立记录核实结论。
export function proof() {
  return {
    verified: false, // 本人及原归属
    register: false, // 核准名册
    history: false, // 原工作经历
    changed: false, // 证件有变化
    changeProof: false, // 已看变更证明
    linkProof: false, // 另有证明且已查清差异
    correct: false, // 原号可用且正确
  };
}
export type Proof = ReturnType<typeof proof>;

// 一份缺原件，双方都要核实名册和经历。
export function needsProof(pair: Pair) {
  return pair.fromUse !== 'AVAILABLE' || pair.toUse !== 'AVAILABLE';
}

// 标记是否匹配由服务端当场判定，不在浏览器保存标记。
export function decide(pair: Pair, from: Proof, to: Proof, choice: string) {
  if (blocker(pair) || !from.verified || !to.verified) return false;
  if (
    needsProof(pair) &&
    [from, to].some(
      (p) => !p.history || !p.register || (p.changed && !p.changeProof),
    )
  )
    return false;
  if (pair.kind === 'SPLIT') return !choice;
  const left = pair.fromUse === 'AVAILABLE' && from.correct;
  const right = pair.toUse === 'AVAILABLE' && to.correct;
  if (choice === 'RECORD_ONLY') return !left && !right;
  return (choice === 'FROM' && left) || (choice === 'TO' && right);
}

// 临时证件只交给本次核验，发送前清掉控件，结束后释放调用对象。
export async function withTemporary<R>(
  draft: { temporaryNumber: string },
  send: (input: { temporaryNumber: string }) => Promise<R>,
) {
  const input = { temporaryNumber: draft.temporaryNumber.trim() };
  draft.temporaryNumber = '';
  try {
    return await send(input);
  } finally {
    input.temporaryNumber = '';
  }
}

// 先处理失权，再区分已获准核对的工资卡冲突和普通版本变化。
export function pairIssue(
  code: number | string,
  cause: unknown,
  opened: boolean,
) {
  if (code === 403 || code === 404) return 'transfer';
  if (code !== 409) return 'failed';
  const reason =
    cause && typeof cause === 'object' && Reflect.get(cause, 'reason');
  if (reason === 'PER_RECORD_CARD_MISMATCH') return 'cards';
  return opened ? 'expired' : 'blocked';
}
