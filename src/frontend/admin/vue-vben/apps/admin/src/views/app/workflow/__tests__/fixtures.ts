// 生成消息的所有键在传输层必填；视图单测只构造当前场景读取的部分投影。
import type {
  OrgApproval,
  WorkChoice,
  WorkDetail,
  WorkForm,
  WorkItem,
  WorkRules,
} from '#/api/composables/enterprise-workflow';

// 构造当前用例需要的组织变更片段。
export function orgApproval(value: Partial<OrgApproval>) {
  return value as OrgApproval;
}

// 构造当前用例需要的工作台候选。
export function workChoice(value: Partial<WorkChoice>) {
  return value as WorkChoice;
}

// 构造当前用例需要的原单详情。
export function workDetail(value: Partial<WorkDetail>) {
  return value as WorkDetail;
}

// 构造当前用例需要的草稿片段。
export function workForm(value: Partial<WorkForm>) {
  return value as WorkForm;
}

// 构造当前用例需要的原单摘要。
export function workItem(value: Partial<WorkItem>) {
  return value as WorkItem;
}

// 构造当前用例需要的规则快照。
export function workRules(value: Partial<WorkRules>) {
  return value as WorkRules;
}
