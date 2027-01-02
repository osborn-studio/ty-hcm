// 待核授权共用生成客户端的认证与选账通道，只提交协议允许的字段。
import type { hcmservicev1_GrantHoldDecision as GrantHoldDecision } from '#/api/generated/hcm/admin/service/v1';

import { hcmApiClient } from '#/api/client';

export type {
  hcmservicev1_AllocationInput as AllocationInput,
  hcmservicev1_AllocationView as AllocationView,
  hcmservicev1_GrantHold as GrantHold,
  hcmservicev1_GrantHoldDecision as GrantHoldDecision,
  hcmservicev1_GrantHoldJob as GrantHoldJob,
} from '#/api/generated/hcm/admin/service/v1';

/** 只列当前账套未处理的申请，身份和账套由服务端会话确定。 */
export async function listGrantHolds() {
  const list = await hcmApiClient.grantHoldReview.ListGrantHolds({});
  return list.items ?? [];
}

/** 核准只能指明申请、受让人和依据，不能改动范围和期限。 */
export async function approveGrantHold(input: GrantHoldDecision) {
  return hcmApiClient.grantHoldReview.ApproveGrantHold({
    id: input.id,
    independent: input.independent,
    jobs: input.jobs,
    proof: input.proof,
    userId: input.userId,
  });
}

/** 放弃只提交申请编号，不产生也不收回任何授权。 */
export async function dropGrantHold(id: string) {
  return hcmApiClient.grantHoldReview.DropGrantHold({ id });
}
