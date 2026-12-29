// 同一次操作共享请求号与不可变正文，409 后保留本地内容等候选择。
import type { Field, Values } from './issue';

import { personnelCommand } from '#/api';

// 依约定用原号原文读取同一次受理，不随表单变化生成另一份命令。
export function sendOnce<T extends object, R>(
  send: (data: { requestId: string } & T) => Promise<R>,
) {
  let original: { requestId: string } & T;
  return personnelCommand<T, R>(
    async (data) => {
      // 只在组件存活期间持有，不写浏览器存储、日志或路由。
      // 按实际传输格式取快照，剔除 Vue 代理和未传的 undefined 字段。
      const body = JSON.stringify(data);
      original = JSON.parse(body);
      return send(original);
    },
    async () => ({ done: true as const, value: await send(original) }),
  );
}

// 原稿或新返回的授权正文展开给表单，不保留请求和定位字段。
export function resumeDraft(draft: {
  content?: { terms?: Values } & Omit<Values, 'company'>;
}): Values {
  const { terms, ...employee } = draft.content ?? {};
  // 原工作仅由原稿定位，不能交给编辑器合并或覆盖。
  delete employee.rehireEmploymentNo;
  return { ...employee, ...terms };
}

// 本地未改的字段跟随最新稿。删除已失效的字段由授权投影再筛选。
export function resolveDraft(old: Values, mine: Values, latest: Values) {
  const merged = { ...latest };
  const keys = Object.keys({ ...old, ...mine }) as Field[];
  for (const key of keys) {
    if (!Object.is(mine[key], old[key]))
      Object.assign(merged, { [key]: mine[key] });
  }
  return merged;
}

// 改店或变更日期后不能引用原岗位的计薪信息和上级。
function resetPost(next: Values) {
  delete next.position;
  delete next.supervisor;
  delete next.payGroup;
  delete next.amount;
}

// 只在跨字段有业务联动时清理。
export function updateTerms(old: Values, changes: Values, locked: boolean) {
  const next = { ...old, ...changes };
  if (locked) next.company = old.company;
  if (old.company !== next.company && !Object.hasOwn(changes, 'store'))
    delete next.store;
  if (
    (old.store && old.store !== next.store) ||
    (old.start && old.start !== next.start)
  )
    resetPost(next);
  if (old.position !== next.position) delete next.supervisor;
  // 切换用工类型时按新类型重查资格。
  if (old.employment !== next.employment) next.seat = 'COUNT';
  if (next.seat !== 'EXEMPT') delete next.exemptReason;
  if (next.employment !== 'FULL_TIME') delete next.noProbation;
  if (next.noProbation) delete next.probationEnd;
  if (next.mode !== 'PROXY') {
    delete next.proxyKind;
    delete next.proxyDetail;
  }
  return next;
}
