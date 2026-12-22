// HCM 角色目录。身份和企业上下文只来自当前会话。
import type { HcmRoleChange, PaginationQuery } from '#/api';

import { useMutation } from '@tanstack/vue-query';

import { hcmApiClient } from '#/api/client';

/** 生成接口只接收页码、页大小和搜索词。 */
export function listHcmRoles(query: PaginationQuery) {
  const term = query.formValues?.query;
  return hcmApiClient.hcmPlatform.ListRoles({
    page: query.paging?.page,
    pageSize: query.paging?.pageSize,
    query: typeof term === 'string' ? term.trim() : undefined,
  });
}

/** 列表由 VxeGrid 分页。授权请求每次重新读取，不跨会话缓存。 */
export function useHcmRoles() {
  const list = useMutation({ mutationFn: listHcmRoles, retry: false });
  const preview = useMutation({
    mutationFn: (command: HcmRoleChange) =>
      hcmApiClient.hcmPlatform.PreviewRole(command),
    retry: false,
  });
  const change = useMutation({
    mutationFn: (command: HcmRoleChange) =>
      hcmApiClient.hcmPlatform.ChangeRole(command),
    retry: false,
  });
  return { change, list, preview };
}
