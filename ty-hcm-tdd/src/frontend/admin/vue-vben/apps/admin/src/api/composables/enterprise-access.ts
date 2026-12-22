// 直授、模拟和本人访问共用生成客户端的认证与选账通道。
import { hcmApiClient } from '#/api/client';

export type {
  hcmservicev1_AccessCase as AccessCase,
  hcmservicev1_AccessDecision as AccessDecision,
  hcmservicev1_AccessOrigin as AccessOrigin,
  hcmservicev1_AccessPanel as AccessPanel,
  hcmservicev1_AccessResult as AccessResult,
  hcmservicev1_DirectChange as DirectChange,
  hcmservicev1_DirectRecord as DirectRecord,
  hcmservicev1_TemplateItem as TemplateItem,
} from '#/api/generated/hcm/admin/service/v1';

export const enterpriseAccess = hcmApiClient.enterpriseAccess;
