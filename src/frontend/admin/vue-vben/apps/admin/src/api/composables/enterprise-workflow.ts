// 业务审批复用生成客户端，所有请求经过当前令牌与账套拦截器。
import { hcmApiClient } from '#/api/client';

export type {
  hcmservicev1_DeskQuery as DeskQuery,
  hcmservicev1_FixedRule as FixedRule,
  hcmservicev1_FlowTarget as FlowTarget,
  hcmservicev1_OrgApproval as OrgApproval,
  hcmservicev1_RuleChange as RuleChange,
  hcmservicev1_WorkAction as WorkAction,
  hcmservicev1_WorkChoice as WorkChoice,
  hcmservicev1_WorkDesk as WorkDesk,
  hcmservicev1_WorkDetail as WorkDetail,
  hcmservicev1_WorkEvents as WorkEvents,
  hcmservicev1_WorkFile as WorkFile,
  hcmservicev1_WorkForm as WorkForm,
  hcmservicev1_WorkItem as WorkItem,
  hcmservicev1_WorkPreview as WorkPreview,
  hcmservicev1_WorkQuery as WorkQuery,
  hcmservicev1_WorkReceipt as WorkReceipt,
  hcmservicev1_WorkRules as WorkRules,
  hcmservicev1_WorkTrace as WorkTrace,
} from '#/api/generated/hcm/admin/service/v1';
export const workflow = hcmApiClient.enterpriseWorkflow;
