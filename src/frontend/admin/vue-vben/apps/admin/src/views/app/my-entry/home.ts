// 首页的清点和标题：一共几项、交了几项、还差什么、现在到哪一步。
import type { EntryData } from './shared/fields';
import type { Entry } from './workflow';

import { entryFields, entryMaterials, missingEntry } from './shared/fields';
import { entryLabel } from './shared/labels';
import { text } from './words';

/** 首页的一项：本人资料整体算一项，每份照片各算一项。 */
export interface EntryItem {
  done: boolean; // 已填好或已交
  editable: boolean; // 现在能不能改
  key: string; // 本人资料或材料类别
  lacking: string[]; // 还没填的内容
  required: boolean; // 选交的不计入总数
}

// 只用到单据的这几项，已办结的旧单可能没有安排。
type Situation = {
  offer?: null | Partial<NonNullable<Entry['offer']>>;
} & Pick<Partial<Entry>, 'actions' | 'reasons' | 'stage'>;

// 本人资料和银行卡在同一页填写，合成一项，没有可见内容就不列。
function profileItem(data: EntryData): EntryItem[] {
  const fields = entryFields(data);
  if (fields.length === 0) return [];
  const missing = missingEntry(data);
  const lacking = fields
    .map((row) => row.key)
    .filter((key) => missing.includes(key));
  const editable = fields.some((row) => row.editable);
  const done = lacking.length === 0;
  return [{ key: 'profile', done, editable, lacking, required: true }];
}

/** 按填写顺序列出全部项目。 */
export function entryItems(data: EntryData): EntryItem[] {
  const photos = entryMaterials(data).map((row) => ({
    key: row.category,
    done: row.present,
    editable: row.editable,
    lacking: [],
    required: row.required,
  }));
  return [...profileItem(data), ...photos];
}

/** 必交项目的总数、已交数和还差数。 */
export function entryTally(items: EntryItem[]) {
  const needed = items.filter((item) => item.required);
  const done = needed.filter((item) => item.done).length;
  return { total: needed.length, done, left: needed.length - done };
}

// 这些阶段的情况对本人是确定的，可以直接写进标题。
const situations: Record<string, string> = {
  APPROVAL_BLOCKED: 'approvePrompt',
  APPROVING: 'approvePrompt',
  CANCELLED: 'cancelledPrompt',
  COMPLETED: 'joinedPrompt',
  PENDING: 'approvePrompt',
  RETURNED: 'returnedPrompt',
  VERIFY: 'verifyPrompt',
};

// 轮到本人填写时用欢迎语，姓名和公司缺哪个就不写哪个。
function welcome(view: Situation, name?: string) {
  const company = view.offer?.names?.company;
  if (!company) return greeting(name);
  return name
    ? text('welcome', { name, company })
    : text('welcomeNew', { company });
}

// 情况由后台文字说明时，标题只写这是谁的单据。
function greeting(name?: string) {
  return name ? entryLabel('greeting', '', { name }) : entryLabel('cardTitle');
}

// 退回后写明要补交几项，没有逐项原因时只写补交。
function returned(view: Situation) {
  const count = Object.keys(view.reasons ?? {}).length;
  return count > 0
    ? entryLabel('correctItems', '', { count })
    : entryLabel('supply');
}

/** 首页标题，写现在是什么情况。 */
export function entryTitle(view: Situation, name?: string) {
  const can = (action: string) => view.actions?.includes(action);
  if (can('SUPPLEMENT')) return returned(view);
  if (can('SAVE') || can('SUBMIT')) return welcome(view, name);
  if (can('CONFIRM')) return text('toCheck');
  const key = situations[view.stage ?? ''];
  return key ? entryLabel(key) : greeting(name);
}
