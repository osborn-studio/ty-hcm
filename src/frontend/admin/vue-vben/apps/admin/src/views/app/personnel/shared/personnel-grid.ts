// Vxe 代理沿用平台的 items、total 回包和分页栏。
import type { VxeGridProps } from '../../../../adapter/vxe-table';

import { PaginationQuery } from '../../../../transport/rest/pagination';

// 页面通过 table-title、toolbar-tools 插槽提供标题和获权操作。
export function personnelGrid<T>(
  columns: VxeGridProps<T>['columns'],
  load: (query: PaginationQuery) => Promise<{ items: T[]; total: number }>,
) {
  return {
    columns,
    height: 'auto',
    stripe: true,
    rowConfig: { isHover: true },
    toolbarConfig: { refresh: true, zoom: true, custom: true },
    pagerConfig: { pageSize: 20, pageSizes: [10, 20, 50, 100] },
    proxyConfig: {
      ajax: {
        // 按服务端分页查询，禁止省略条数。
        query: ({
          page,
        }: {
          page: { currentPage: number; pageSize: number };
        }) =>
          load(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
            }),
          ),
      },
    },
  };
}
