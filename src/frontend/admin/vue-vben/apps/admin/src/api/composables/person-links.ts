// 账号和员工对应的六个接口。类型和地址都来自生成的客户端，这里只补固定取值和失败原因。
import type {
  hcmservicev1_PersonLinkSubmit as LinkApplication,
  hcmservicev1_PersonLinkApproval as LinkApproval,
  hcmservicev1_PersonLinkReturn as LinkReturn,
  hcmservicev1_PersonLinkCandidateQuery as PeopleQuery,
} from '#/api/generated/hcm/admin/service/v1';

import { hcmApiClient } from '#/api/client';

export type {
  hcmservicev1_PersonLink as PersonLink,
  hcmservicev1_PersonLinkCandidate as LinkPerson,
  hcmservicev1_PersonLinkEmployee as LinkEmployee,
  hcmservicev1_PersonLinkSubmit as LinkApplication,
} from '#/api/generated/hcm/admin/service/v1';

/** 从哪里找员工：本人的花名册，或还没有档案的核准名单。 */
export type LinkSource = 'LIST' | 'ROSTER';
/** 清单的两个视图：待核、已处理。 */
export type LinkView = 'DONE' | 'OPEN';

/** 接口文件第 5 节的全部失败原因。 */
export const LINK_REASONS = [
  'SESSION_INVALID',
  'PERSON_LINK_FORBIDDEN',
  'PERSON_LINK_ROSTER',
  'PERSON_LINK_SAME_PERSON',
  'PERSON_LINK_INVALID',
  'PERSON_LINK_NOT_FOUND',
  'PERSON_LINK_PERSON',
  // 提交或通过时，账号、员工和提交人有变化。
  'PERSON_LINK_ACCOUNT',
  'PERSON_LINK_PENDING',
  'PERSON_LINK_TAKEN',
  'PERSON_LINK_SUBMITTER',
  'PERSON_LINK_CONFLICT',
  'PERSON_LINK_NAME',
  'PERSON_LINK_CLOSED',
  'ACCOUNT_LAST_ADMIN',
  'PERSON_LINK_UNAVAILABLE',
] as const;
export type LinkReason = (typeof LINK_REASONS)[number];

/** 取出接口文件里的失败原因，其他错误返回空。 */
export function linkReason(error: unknown): '' | LinkReason {
  const reason = (error as { reason?: string } | null)?.reason;
  return LINK_REASONS.find((v) => v === reason) ?? '';
}

const api = () => hcmApiClient.personLinkReview;

/** 按姓名或工号找员工。条件在正文里，不进网址。 */
export function findLinkPeople(input: { source: LinkSource } & PeopleQuery) {
  return api().FindPersonLinkCandidates(input);
}

/** 提交申请，不改账号、关联和授权。 */
export function submitLink(input: LinkApplication) {
  return api().SubmitPersonLink(input);
}

/** 读取清单。网址里只有视图和页码。 */
export function listLinks(input: {
  page: number; // 第几页
  pageSize: number; // 每页几份
  view: LinkView; // 待核或已处理
}) {
  return api().ListPersonLinks(input);
}

/** 通过，带回看到的版本和姓名确认。 */
export function approveLink(input: LinkApproval) {
  return api().ApprovePersonLink(input);
}

/** 退回，必须写原因。 */
export function returnLink(input: LinkReturn) {
  return api().ReturnPersonLink(input);
}

/** 提交人撤回自己的申请。 */
export function withdrawLink(id: string) {
  return api().WithdrawPersonLink({ id });
}
