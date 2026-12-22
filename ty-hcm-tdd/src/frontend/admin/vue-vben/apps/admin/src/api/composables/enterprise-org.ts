// 沿用统一客户端、选账上下文和 HTTP 错误拦截器，申请字段只使用生成契约。
import { hcmApiClient } from '#/api/client';

export type {
  hcmservicev1_OrgApplication as OrgApplication,
  hcmservicev1_OrgApproval as OrgApproval,
  hcmservicev1_OrgDecision as OrgDecision,
  hcmservicev1_OrgIntent as OrgIntent,
  hcmservicev1_OrgReview as OrgReview,
  hcmservicev1_OrgSnapshot as OrgSnapshot,
  hcmservicev1_OrgTree as OrgTree,
} from '#/api/generated/hcm/admin/service/v1';

export const enterpriseOrg = hcmApiClient.enterpriseOrg;
