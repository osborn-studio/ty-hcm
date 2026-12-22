// HCM 用户管理客户端。身份、企业和账套上下文只来自当前会话。
import type {
  HcmAccountChange,
  HcmAccountConfirm,
  HcmAccountFilter,
  HcmAccountPeopleFilter,
} from '#/api';

import { useMutation } from '@tanstack/vue-query';

import { hcmApiClient } from '#/api/client';

/** 账号列表只提交服务端协议允许的分页和筛选字段。 */
export function listHcmAccounts(input: HcmAccountFilter) {
  return hcmApiClient.hcmPlatform.ListAccounts({
    page: input.page,
    pageSize: input.pageSize,
    query: input.query?.trim(),
    roleId: input.roleId,
    status: input.status,
  });
}

/** 账号详情只使用协议要求的账号编号。 */
export function getHcmAccount(id: number) {
  return hcmApiClient.hcmPlatform.GetAccount({ id });
}

/** 人员候选只提交分页和搜索词，不接收人员核准证据。 */
export function listHcmAccountPeople(input: HcmAccountPeopleFilter) {
  return hcmApiClient.hcmPlatform.ListAccountPeople({
    page: input.page,
    pageSize: input.pageSize,
    query: input.query?.trim(),
  });
}

/** 预览只提交九个协议字段，口令由页面预先加密且不在此记录。 */
export function previewHcmAccount(input: HcmAccountChange) {
  return hcmApiClient.hcmPlatform.PreviewAccount({
    action: input.action,
    expectedVersion: input.expectedVersion,
    id: input.id,
    password: input.password,
    personKey: input.personKey,
    realname: input.realname,
    reason: input.reason,
    requestKey: input.requestKey,
    username: input.username,
  });
}

/** 确认只回传原预览标识，禁止浏览器替换冻结内容。 */
export function changeHcmAccount(input: HcmAccountConfirm) {
  return hcmApiClient.hcmPlatform.ChangeAccount({
    action: input.action,
    id: input.id,
    requestKey: input.requestKey,
    ticket: input.ticket,
  });
}

/** 统一创建不自动重试且不缓存结果的账号 mutation。 */
function createAccountMutation<TInput, TOutput>(
  mutationFn: (input: TInput) => Promise<TOutput>,
) {
  return useMutation({ gcTime: 0, mutationFn, retry: false });
}

/** 各 mutation 不保留结果，避免跨身份复用授权数据。 */
export function useHcmAccounts() {
  const list = createAccountMutation(listHcmAccounts);
  const detail = createAccountMutation(getHcmAccount);
  const people = createAccountMutation(listHcmAccountPeople);
  const preview = createAccountMutation(previewHcmAccount);
  const change = createAccountMutation(changeHcmAccount);
  return { list, detail, people, preview, change };
}
