// 保存以前列出改了哪几项。只用来给人看，提交什么仍由原来的字段清单决定。
import type { DirectoryOptions, Resource, Row } from './model';

import { bookUserChange, change, unseen } from './model';

/** 变化表里的一行。 */
export interface DraftRow {
  /** 之后的内容。 */
  after: string;
  /** 现在的内容。 */
  before: string;
  /** 字段名。 */
  key: string;
  /** 项目名称。 */
  label: string;
}

/** 换名字要用的目录和词条。 */
export interface DraftNames {
  /** 有权看到的关联目录，没有读到的可以不给。 */
  options: Partial<DirectoryOptions>;
  /** 字段名、类型和状态的文字。 */
  t: (key: string) => string;
}

/** 打开时和正在改的同一条资料。 */
export interface DraftPair {
  /** 哪一类目录。 */
  kind: Resource;
  /** 打开时的资料。 */
  old: Row;
  /** 正在改的草稿。 */
  row: Row;
}

// 编号要换成名字的字段。
const links: Record<string, keyof DirectoryOptions> = {
  leaderId: 'user',
  orgUnitId: 'org',
  orgUnitIds: 'org',
  parentId: 'org',
  positionIds: 'position',
  primaryPositionId: 'position',
  roleIds: 'role',
};

/** 编号换成名字。看不到名字的合成一句说明，放在最后。 */
function named(
  ids: number[],
  source: keyof DirectoryOptions,
  { options, t }: DraftNames,
) {
  const rows = new Map(options[source]?.map((row) => [row.id, row]));
  const names = ids.filter(Boolean).map((id) => {
    const row = rows.get(id);
    return row?.name || row?.realname;
  });
  const known = names.filter(Boolean);
  // 有几个看不到都只说一次。
  if (known.length < names.length) known.push(t(unseen(source)));
  return known.join('、');
}

/** 一个字段的文字。没有内容返回空，由变化表写「没有记录」。 */
export function fieldText(key: string, row: Row, words: DraftNames): string {
  const { t } = words;
  const value = row[key as keyof Row];
  const source = links[key];
  if (source) {
    const ids = Array.isArray(value) ? value : [value];
    return named(ids as number[], source, words);
  }
  // 状态、类型和是非用词条，权限只写有几项。
  if (key === 'status')
    return t(['NORMAL', 'ON'].includes(String(value)) ? 'on' : 'off');
  if (key === 'type' && value) return t(`kind.${value}`);
  if (key === 'isLegalEntity') return t(value ? 'yes' : 'no');
  if (Array.isArray(value)) return String(value.length);
  return value === undefined ? '' : String(value);
}

/** 改过的项目。新建时没有「现在」，不列。 */
export function draftRows(
  { kind, old, row }: DraftPair,
  names: DraftNames,
): DraftRow[] {
  if (!old.id) return [];
  // 与实际提交用同一份字段清单，表里没有的就不会提交。
  const made =
    kind === 'user' ? bookUserChange(old, row, '') : change(kind, old, row, '');
  return (made?.updateMask ?? []).map((key) => ({
    key,
    label: names.t(key),
    before: fieldText(key, old, names),
    after: fieldText(key, row, names),
  }));
}
