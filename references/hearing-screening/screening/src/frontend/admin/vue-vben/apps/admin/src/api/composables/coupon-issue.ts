import { apiClient } from '#/api/client';
import { queryClient } from '#/plugins/vue-query';
import { type PaginationQuery } from '#/transport/rest';

// 优惠券发放记录列表（CV-03；命令式，门店核销菜单下；retry:0 命令式拉取）
export async function fetchListCouponIssues(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listCouponIssues', params],
    queryFn: () => apiClient.followUpService.ListCouponIssues(params.toRawParams()),
    retry: 0,
  });
}
