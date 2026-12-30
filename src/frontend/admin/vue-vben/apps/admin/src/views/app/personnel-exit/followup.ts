// 图47按事项原版次办理，改派和更正都不覆盖原记录。
import type { PersonnelGroups, PersonnelResult } from '#/api';

type Exit = PersonnelGroups['exit'];
type Reply = PersonnelResult<Exit['ReadPersonnelFollowups']>;
type Source = Partial<NonNullable<Reply['items']>[number]>;
export type Item = {
  actions?: string[]; // 本项可办动作
  candidates?: { memberId?: string; name?: string }[]; // 改派候选
  note?: string; // 可见说明
  ownerName?: string; // 当前获权姓名
  title?: string; // HR 填写的事项
} & Omit<Source, 'candidates'>;
export interface Task {
  item: Item; // 原项
  caseId: string; // 原单
  action: string; // 本次办理
}
export interface Evidence {
  proofRef?: string; // 已核依据
  differenceRef?: string; // 下游差异
  ownerMemberId?: string; // 新负责人
  result?: string; // 人工结果
  receiptKey?: string; // 业务回执
  receiptRef?: string; // 核实凭据
}
export const results = [
  'UNRESOLVED',
  'NOT_RECEIVED',
  'ACCEPTED',
  'CLOSED',
  'REJECTED',
];
const actions = new Set([
  'CLOSE',
  'CORRECT',
  'MANUAL_CHECK',
  'MANUAL_RESULT',
  'NOTE',
  'REASSIGN',
]);

type Original = Partial<NonNullable<Reply['handovers']>[number]>;

// 原清单只表达送审时的状态，无跟进件就没有任何办理动作。
function originalItem({ title, ownerName, note, completed }: Original): Item {
  let status = 'UNKNOWN';
  if (completed !== undefined) status = completed ? 'CLOSED' : 'PENDING';
  return { title, ownerName, note, kind: 'CUSTOM', status };
}

// 跟进件顺序和历史保持不变，只补原清单的标题和说明。
export function checklist(reply: { handovers?: Original[]; items?: Item[] }) {
  const originals = reply.handovers ?? [];
  const current = reply.items ?? [];
  const byId = new Map(
    originals.filter((x) => x.followupId).map((x) => [x.followupId, x]),
  );
  const items = current.map((item) => {
    const source = byId.get(item.id);
    if (!source) return item;
    byId.delete(item.id);
    const title = item.title ?? source.title;
    const note = item.note ?? source.note;
    return { ...item, title, note };
  });
  const remaining = originals.filter(
    (x) => !x.followupId || byId.has(x.followupId),
  );
  return [...items, ...remaining.map((x) => originalItem(x))];
}

// 完成后不能反向更新，前件只读。
export function followupActions(item: Item) {
  if (!item.id || item.superseded) return [];
  return (item.actions ?? []).filter(
    (key) => actions.has(key) && !(key === 'CLOSE' && item.status === 'CLOSED'),
  );
}

// 系统核对不能从员工离职状态推测。
function state(item: Item) {
  if (item.status === 'CLOSED' || item.status === 'NOT_APPLICABLE')
    return item.status;
  if (item.kind === 'CUSTOM' && item.status === 'PENDING') return 'PENDING';
  const result = item.deliveryState ?? item.status ?? '';
  return ['CHECKING', 'MANUAL', ...results].includes(result)
    ? result
    : 'UNKNOWN';
}

// 人工办结时后端以办结人填写的依据替换原引用，其他用途不可将引用当作文字。
function completedNote(item: Item) {
  if (item.routing !== 'MANUAL' || item.status !== 'CLOSED') return item.note;
  const parts = [item.note, item.proofRef].filter(Boolean);
  return [...new Set(parts)].join(' · ') || undefined;
}

// 仅展示获权的业务说明，不把证据编号作为说明。
export function entries(items: Item[]) {
  return items.map((item) => ({
    title: item.title,
    kind: item.kind,
    owner: item.ownerName,
    note: completedNote(item),
    state: state(item),
  }));
}

// 所有核对引用必须是单行、非空、最多128字。
function evidence(value?: string) {
  const text = value?.trim() ?? '';
  if (!text || [...text].length > 128 || /\p{Cc}/u.test(text)) invalid();
  return text;
}

// 错误统一交给页面安全提示。
function invalid(): never {
  throw Object.assign(new Error('PER_INVALID'), { code: 400 });
}

// 已明确结果要求业务回执，未查清不能携带旧回执。
export function terminal(value?: string) {
  return !!value && ['ACCEPTED', 'CLOSED', 'REJECTED'].includes(value);
}

// 人工核查按本次结论只登记必要凭据。
function delivery(values: Evidence) {
  const { result } = values;
  if (!result || !results.includes(result)) invalid();
  if (!terminal(result)) return { result };
  return {
    result,
    receiptKey: evidence(values.receiptKey),
    receiptRef: evidence(values.receiptRef),
  };
}

// 每次只取获准候选的成员，姓名不写入请求。
function candidate(item: Item, id?: string) {
  if (!id || !item.candidates?.some((x) => x.name && x.memberId === id))
    invalid();
  return id;
}

// 必须具备当前命令对应的方法，成功时允许接口返回空正文。
function required<T>(method: T | undefined): T {
  if (!method) invalid();
  return method;
}

// 完成、补记、更正和改派共用原事项依据。
type Base = {
  caseId: string;
  expectedVersion: string;
  followupId: string;
  proofRef: string;
  requestId: string;
};
function update(api: Partial<Exit>, task: Task, values: Evidence, base: Base) {
  const { item, action } = task;
  if (!item.edition) invalid();
  const input = { ...base, expectedEdition: item.edition };
  if (action === 'CLOSE') return required(api.ClosePersonnelFollowup)(input);
  if (action === 'NOTE')
    return required(api.AddPersonnelFollowupNote)({
      ...input,
      noteKey: base.requestId,
    });
  if (action === 'REASSIGN') {
    const ownerMemberId = candidate(item, values.ownerMemberId);
    return required(api.ReassignPersonnelFollowup)({ ...input, ownerMemberId });
  }
  return correction(api, item, values, input);
}

// 根据原事项是否已有下游投递决定差异凭证。
function correction(
  api: Partial<Exit>,
  item: Item,
  values: Evidence,
  input: { expectedEdition: string } & Base,
) {
  // 无下游的人工更正不夹带差异依据。
  const difference =
    item.routing === 'MANUAL'
      ? {}
      : { differenceRef: evidence(values.differenceRef) };
  return required(api.CorrectPersonnelFollowup)({
    ...input,
    ...difference,
    correctionKey: input.requestId,
  });
}

// 只核验本次动作原事项的授权，投递和交接的版次不得混用。
function target(task: Task, values: { requestId: string } & Evidence): Base {
  const { caseId, item, action } = task;
  if (
    !caseId ||
    !item.id ||
    !item.version ||
    !followupActions(item).includes(action)
  )
    invalid();
  return {
    caseId,
    followupId: item.id,
    expectedVersion: item.version,
    requestId: values.requestId,
    proofRef: evidence(values.proofRef),
  };
}

// 每个动作使用它自己的请求号。人工核对仍然使用事项版本。
export async function sendFollowup(
  api: Partial<Exit>,
  task: Task,
  values: { requestId: string } & Evidence,
) {
  const base = target(task, values);
  if (task.action === 'MANUAL_CHECK')
    return required(api.ManualCheckPersonnelFollowup)(base);
  if (task.action === 'MANUAL_RESULT')
    return required(api.RecordPersonnelFollowupDelivery)({
      ...base,
      ...delivery(values),
    });
  return update(api, task, values, base);
}
