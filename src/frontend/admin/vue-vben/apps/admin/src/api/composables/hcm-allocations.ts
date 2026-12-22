// HCM 成员角色分配客户端。身份、企业和账套只由服务端会话确定。
import type {
  HcmAllocationConfirm,
  HcmAllocationInput,
  HcmAllocationQuery,
  HcmScopeChoice,
} from '#/api';

import { useMutation } from '@tanstack/vue-query';

import { hcmApiClient } from '#/api/client';

/** 读取只提交角色和可选账号，禁止夹带其他查询条件。 */
export function readHcmAllocations(input: HcmAllocationQuery) {
  return hcmApiClient.hcmPlatform.GetAllocation({
    roleId: input.roleId,
    userId: input.userId,
  });
}

/** 每个 Choice 只保留事项、对象标识及可选业务日期。 */
function pickHcmScopeChoice(choice: HcmScopeChoice): HcmScopeChoice {
  return {
    dateFrom: choice.dateFrom,
    dateTo: choice.dateTo,
    itemId: choice.itemId,
    objectIds: choice.objectIds,
  };
}

/** 预览只提交协议十字段，并逐项拣选嵌套 Choice。 */
export function previewHcmAllocation(input: HcmAllocationInput) {
  return hcmApiClient.hcmPlatform.PreviewAllocation({
    action: input.action,
    choices: input.choices?.map(pickHcmScopeChoice),
    from: input.from,
    guardVersion: input.guardVersion,
    reason: input.reason,
    requestKey: input.requestKey,
    roleId: input.roleId,
    sourceVersion: input.sourceVersion,
    until: input.until,
    userId: input.userId,
  });
}

/** 确认只回传原请求五字段，不重新发送预览内容。 */
export function changeHcmAllocation(input: HcmAllocationConfirm) {
  return hcmApiClient.hcmPlatform.ChangeAllocation({
    action: input.action,
    requestKey: input.requestKey,
    roleId: input.roleId,
    ticket: input.ticket,
    userId: input.userId,
  });
}

/** 本人范围使用空请求，身份只来自统一认证上下文。 */
export function myHcmScopes() {
  return hcmApiClient.hcmPlatform.MyScopes({});
}

/** 统一创建不自动重试且不保留结果的分配 mutation。 */
function createAllocationMutation<TInput, TOutput>(
  mutationFn: (input: TInput) => Promise<TOutput>,
) {
  return useMutation({ gcTime: 0, mutationFn, retry: false });
}

/** 四个操作共享无重试语义，mine 保持无参调用。 */
export function useHcmAllocations() {
  const read = createAllocationMutation(readHcmAllocations);
  const preview = createAllocationMutation(previewHcmAllocation);
  const change = createAllocationMutation(changeHcmAllocation);
  const mine = useMutation({
    gcTime: 0,
    mutationFn: myHcmScopes,
    retry: false,
  });
  return { read, preview, change, mine };
}
