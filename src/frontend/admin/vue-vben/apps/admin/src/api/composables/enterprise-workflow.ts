// 业务审批复用生成客户端，所有请求经过当前令牌与账套拦截器。
import { hcmApiClient } from '../client';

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

// 组织申请和原工作台没有人事筛选，兼容旧的分页与快照参数。
const client = hcmApiClient.enterpriseWorkflow;
type Desk = Parameters<typeof client.WorkflowDesk>[0];
type Filters = 'from' | 'keyword' | 'matter' | 'storeId' | 'to';
type DeskInput = Omit<Desk, Filters> & Partial<Pick<Desk, Filters>>;

export const workflow = {
  ...client,
  // 未提供的筛选保持 undefined，生成客户端不追加这些参数。
  WorkflowDesk(input: DeskInput) {
    return client.WorkflowDesk({
      from: undefined,
      keyword: undefined,
      matter: undefined,
      storeId: undefined,
      to: undefined,
      ...input,
    });
  },
};
