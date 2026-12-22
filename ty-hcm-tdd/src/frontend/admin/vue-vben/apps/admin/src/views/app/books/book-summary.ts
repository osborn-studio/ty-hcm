// 账套显示只消费后端核准后的可见摘要。
import type { RouteRecordStringComponent } from '@vben/types';

import type { BookOption } from '#/api/generated/hcm/hcm/service/v1';

// 界面使用业务名称。缺资料或无权时不展示原始编号。
export function bookSummary(row: Partial<BookOption>, locale: string) {
  const zh = locale === 'zh-CN';
  if (row.scopeState === 'RESTRICTED')
    return zh ? '仅限已授权的业务范围' : 'Only authorized business activities';
  const names = row.organizationNames?.filter(Boolean);
  if (row.scopeState !== 'READY' || row.business !== 'HR' || !names?.length)
    return zh ? '范围暂时无法核实' : 'Scope temporarily unavailable';
  return [
    zh ? '人力资源' : 'Human resources',
    names.join(zh ? '、' : ', '),
  ].join(' · ');
}

// 只有当次选择仍有效且有其他候选时才开放切换。
export function showSwitch(
  current: Partial<BookOption> | undefined,
  count: number,
) {
  return Boolean(current?.id) && count > 1;
}

// 企业配置与独立核准的开账任务均可按权进入，不能从角色推断。
export function settingsEntry(
  current: Partial<BookOption> | undefined,
  openings: number,
) {
  return Boolean(
    current?.id &&
      ((current.admin && current.enterpriseManagement) || openings > 0),
  );
}

// 保留动态授权路由和待选重定向，日常切换改从顶部办理。
export function presentBooksRoute(
  routes: RouteRecordStringComponent[],
): RouteRecordStringComponent[] {
  return routes.map((root) => {
    if (!root.children?.length || root.redirect === '/app/books') return root;
    const children = root.children.map((row) =>
      row.path === '/app/books'
        ? { ...row, meta: { ...row.meta, hideInMenu: true, title: '业务账套' } }
        : row,
    );
    return { ...root, children };
  });
}
