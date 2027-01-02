// Vxe 代理沿用平台的 items、total 回包和分页栏。
import type { VxeGridProps } from '../../../../adapter/vxe-table';

import { preferences } from '@vben/preferences';

import { PaginationQuery } from '../../../../transport/rest/pagination';

type Loader<T> = (
  query: PaginationQuery,
) => Promise<{ items: T[]; total: number }>;
interface PageEvent {
  page: { currentPage: number; pageSize: number }; // Vxe 页码和页长
}

// 按服务端分页查询，禁止省略条数。
function proxy<T>(load: Loader<T>) {
  return {
    query: ({ page }: PageEvent) =>
      load(
        new PaginationQuery({
          paging: { page: page.currentPage, pageSize: page.pageSize },
        }),
      ),
  };
}

// 英文列名更长，列宽放大四分之一，单词不会从中间断开。
export function columnWidth(width: number) {
  return preferences.app.locale === 'en-US' ? Math.round(width * 1.25) : width;
}

// 页面通过 table-title、toolbar-tools 插槽提供标题和获权操作。
export function personnelGrid<T>(
  columns: VxeGridProps<T>['columns'],
  load: Loader<T>,
) {
  return {
    columns,
    // 文字和日期一律靠左，方便从上往下扫。
    align: 'left' as const,
    // 说明和操作放不下时换行，不截断。
    showOverflow: false,
    height: 'auto',
    // 行与行之间只用细线分开。
    stripe: false,
    rowConfig: { isHover: true },
    toolbarConfig: { refresh: true, zoom: true, custom: true },
    pagerConfig: { pageSize: 20, pageSizes: [10, 20, 50, 100] },
    proxyConfig: { ajax: proxy(load) },
  };
}
