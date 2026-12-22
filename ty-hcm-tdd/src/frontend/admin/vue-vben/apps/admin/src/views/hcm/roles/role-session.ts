import type { RoleAction, RoleFields } from './role-form';

// 预览后冻结一次操作的内容。提交失败必须沿用同一个请求标识。
import type { HcmRole, HcmRoleChange } from '#/api';

/** 依据当前表单创建一次预览请求。 */
export function makeChange(
  action: RoleAction,
  fields: RoleFields,
  row?: Pick<HcmRole, 'id' | 'version'>,
): HcmRoleChange {
  return {
    ...fields,
    action,
    // 旧入口由后端分配编码，序列化时继续省略此字段。
    code: undefined,
    expectedVersion: row?.version ?? '0',
    guardVersion: undefined,
    id: row?.id ?? 0,
    requestKey: crypto.randomUUID(),
  };
}

/** 确认只补充授权版本，不再读取可能变化的输入。 */
export function reviewChange(input: HcmRoleChange, guardVersion: string) {
  return {
    command: Object.freeze({ ...input, guardVersion }),
    expiresAt: Date.now() + 10 * 60 * 1000,
  };
}

/** 过期必须重新预览。 */
export function reviewExpired(
  review: ReturnType<typeof reviewChange>,
  now = Date.now(),
) {
  return now >= review.expiresAt;
}

/** 每个页面独立记录最近一次查询。晚到结果只读取最新分页。 */
export function latestPage<T>() {
  type Rows = { items: T[]; total: string };
  let generation = 0;
  let visible: Rows = { items: [], total: '0' };
  return {
    // 仅采纳当前查询，返回最新可显示内容。
    accept(id: number, page: Rows) {
      if (id === generation) visible = page;
      return visible;
    },
    begin: () => ++generation,
    // 清理数据时让所有未返回的请求失效。
    clear() {
      generation++;
      visible = { items: [], total: '0' };
    },
    current: (id: number) => id === generation,
  };
}
