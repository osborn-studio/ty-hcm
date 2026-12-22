// 所有请求经过平台生成客户端，复用登录、选账、错误和凭证刷新通道。
import type { HcmRole } from '#/api';

import { hcmApiClient } from '#/api/client';

export type {
  hcmservicev1_RoleTemplate as RoleTemplate,
  hcmservicev1_TemplateChange as TemplateChange,
  hcmservicev1_TemplateImpact as TemplateImpact,
  hcmservicev1_TemplateRule as TemplateRule,
} from '#/api/generated/hcm/admin/service/v1';

export const enterpriseRoles = hcmApiClient.enterpriseRoles;

// 按名称或编码搜索后，收齐每一页供来源和状态组合筛选。分页期间发生变更请重读。
export async function listDefinitions(keyword: string) {
  const rows = new Map<number, HcmRole>();
  const query = keyword.trim();
  const pageSize = 100;
  for (let page = 1, total = ''; ; page++) {
    const result = await enterpriseRoles.ListDefinitions({
      page,
      pageSize,
      query,
    });
    if (!total) total = result.total ?? '';
    if (total !== result.total || !/^\d+$/u.test(total))
      throw new Error('Role total changed');
    for (const row of result.items ?? []) {
      if (!row.id || rows.has(row.id)) throw new Error('Invalid role page');
      rows.set(row.id, row);
    }
    if (String(rows.size) === total) return [...rows.values()];
    if (!result.items?.length || rows.size > Number(total))
      throw new Error('Missing role page');
  }
}
