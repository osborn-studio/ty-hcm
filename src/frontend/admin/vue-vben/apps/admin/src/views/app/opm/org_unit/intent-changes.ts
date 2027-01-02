// 把服务端预览整理成变化表，只重排已有内容，不推断没有返回的影响。
import type { Row } from '../../directory/model';
import type { IntentKind } from './intent';

import type { OsChangeRow } from '#/components/os/os-change.vue';

/** 预览里会变的内容。 */
export interface IntentChange {
  /** 办理后的组织路径。 */
  after?: string;
  /** 办理哪一种变更。 */
  kind: IntentKind;
  /** 拟任负责人，明确清空时写未配置，没有涉及就不给。 */
  leader?: string;
  /** 办理前的组织。 */
  row: Row;
  /** 合并时的承接组织。 */
  target?: string;
}

/** 本页词条和公用词条的取法。 */
export interface IntentWords {
  /** 取申请抽屉自己的词条。 */
  t: (key: string) => string;
  /** 取公用词条。 */
  w: (key: string) => string;
}

/** 现任负责人。有编号却没有姓名是没有读到，不说成没有。 */
function current(row: Row, { t, w }: IntentWords) {
  return row.leaderName || (row.leaderId ? w('unread') : t('noOwner'));
}

/** 停用和合并只改状态，合并另写由谁承接。 */
function stopped({ kind, target }: IntentChange, { t, w }: IntentWords) {
  const status = {
    label: w('impact.status'),
    before: w('impact.on'),
    after: w('impact.off'),
  };
  return kind === 'MERGE'
    ? [status, { label: t('target'), before: undefined, after: target }]
    : [status];
}

/** 停用和合并改状态，其余改路径，涉及负责人时另加一行。 */
export function intentChanges(
  change: IntentChange,
  words: IntentWords,
): OsChangeRow[] {
  const { after, kind, leader, row } = change;
  if (kind === 'DISABLE' || kind === 'MERGE') return stopped(change, words);
  // 新增的组织现在还不存在，负责人一栏也没有现任。
  const nothing = kind === 'CREATE' ? words.w('impact.nothing') : undefined;
  const lead = {
    label: words.t('leader'),
    before: nothing ?? current(row, words),
    after: leader,
  };
  // 只换负责人时路径不变，不列出来。
  if (kind === 'LEADER') return [lead];
  const path = {
    label: words.w('impact.path'),
    before: nothing ?? row.history?.pathName,
    after,
  };
  return leader ? [path, lead] : [path];
}
