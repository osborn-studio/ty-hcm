// 网址带的单据编号。进页面前从地址里取走，只在内存里交给对应的清单，用一次就没有了。
import type { RouteLocationNormalized } from 'vue-router';

/** 哪一类单据。人事和组织变更各有各的编号，不能拿去查另一类。 */
type CaseKind = 'org' | 'personnel';

const PENDING_PATH = '/app/workbench/pending'; // 我的待办
// 组织变更在这两页办，每人只有其中一页。没有权限的人没有这个名称的页面，不取编号。
const orgPages = new Set<unknown>(['OrganizationDesk', 'WorkspaceHome']);
const held: Partial<Record<CaseKind, string>> = {}; // 等页面来取的编号

/** 记住要打开哪张单据。空的不算，重复的参数只取第一个。 */
export function holdCase(raw: unknown, kind: CaseKind = 'personnel') {
  const first = Array.isArray(raw) ? raw[0] : raw;
  held[kind] = typeof first === 'string' && first ? first : undefined;
}

/** 取走编号，刷新列表或返回时不会再打开一次。 */
export function takeCase(kind: CaseKind = 'personnel') {
  const caseId = held[kind];
  held[kind] = undefined;
  return caseId;
}

/**
 * 待办网址带了编号时，取走编号并换成干净的地址。
 * 页面按完整地址挂载，在页面里去掉编号会整页重建，所以要在进页面前办。
 */
export function enterPending(to: RouteLocationNormalized) {
  const { caseId, tab } = to.query;
  const org = orgPages.has(to.name);
  if (caseId === undefined || (!org && to.path !== PENDING_PATH)) return;
  // 卡住的人事单据由原来的页签链接处理。
  if (!org && tab === 'blocked') return;
  holdCase(caseId, org ? 'org' : 'personnel');
  return { path: to.path, replace: true };
}
