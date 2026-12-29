import { Candidate, JobPosition } from '../../types';
import { InterviewEvaluation, InterviewRecord, InterviewStageType, OrganizationSettings } from './interview-types';
import { canonicalizeRecruitingStage, expandRecruitingStagesForRuntime, normalizeRecruitingStages } from './recruiting-flow-template-utils';

export type BroadPipelineStage = 'screening' | 'ai_interview' | 'hr_round1' | 'business_review' | 'business_round2' | 'offer' | 'completed' | 'rejected';
export type PipelineAuthority = 'workflow' | 'ai' | 'manual';

export interface CandidatePipelineState {
  stage: BroadPipelineStage;
  stageLabel?: string;
  updatedAt: string;
  note?: string;
  offerSent?: boolean;
  authority?: PipelineAuthority;
  manualOverrideAt?: string;
}

export type CandidatePipelineStore = Record<string, CandidatePipelineState>;

export const PIPELINE_STORAGE_KEY = 's_ai_candidate_pipeline_v1';
export const DEFAULT_RECRUITING_FLOW = ['HR简历筛选', 'AI面试', 'HR面试', '业务部门简历筛选', '业务部门面试', 'Offer', '待入职'];

export const CANDIDATE_FLOW_SNAPSHOT_STORAGE_KEY = 's_ai_candidate_flow_snapshots_v1';
type CandidateFlowSnapshot = { candidateId:string; positionId?:string; positionTitle?:string; stages:string[]; createdAt:string };
function readFlowSnapshots():Record<string,CandidateFlowSnapshot>{
  if(typeof window==='undefined'||!window.localStorage)return {};
  try{return JSON.parse(window.localStorage.getItem(CANDIDATE_FLOW_SNAPSHOT_STORAGE_KEY)||'{}') as Record<string,CandidateFlowSnapshot>;}catch{return {};}
}
export function getCandidateFlow(candidate:Candidate,position?:JobPosition){
  const live=getPositionFlow(position);
  if(typeof window==='undefined'||!window.localStorage)return live;
  const snapshots=readFlowSnapshots();
  const existing=snapshots[candidate.id];
  if(existing?.stages?.length)return existing.stages;
  if(['resume_review','pending_review'].includes(candidate.status))return live;
  const snapshot:CandidateFlowSnapshot={candidateId:candidate.id,positionId:position?.id,positionTitle:position?.title||candidate.position,stages:live,createdAt:new Date().toISOString()};
  try{window.localStorage.setItem(CANDIDATE_FLOW_SNAPSHOT_STORAGE_KEY,JSON.stringify({...snapshots,[candidate.id]:snapshot}));}catch{}
  return live;
}
export function refreshCandidateFlowSnapshot(candidate:Candidate,position?:JobPosition){
  const snapshots=readFlowSnapshots();const stages=getPositionFlow(position);const snapshot:CandidateFlowSnapshot={candidateId:candidate.id,positionId:position?.id,positionTitle:position?.title||candidate.position,stages,createdAt:new Date().toISOString()};
  if(typeof window!=='undefined'&&window.localStorage)try{window.localStorage.setItem(CANDIDATE_FLOW_SNAPSHOT_STORAGE_KEY,JSON.stringify({...snapshots,[candidate.id]:snapshot}));}catch{}
  return stages;
}

const AUTHORITY_WEIGHT: Record<PipelineAuthority, number> = { workflow: 1, ai: 2, manual: 3 };

export function normalizePositionTitle(value: string) {
  return (value || '').replace(/[（(].*$/, '').replace(/\s+/g, '').trim();
}

export function findCandidatePosition(candidate: Candidate, positions: JobPosition[]) {
  const normalized = normalizePositionTitle(candidate.position);
  return positions.find((position) => {
    const target = normalizePositionTitle(position.title);
    return target === normalized || target.includes(normalized) || normalized.includes(target) || position.id === candidate.position;
  });
}

export function cleanStageLabel(value: string) {
  return (value || '')
    .replace(/^\s*\d+[\.、]\s*/, '')
    .replace(/\s*[（(](?:一|二|三|四|五|六|七|八|九|十|第?\d+)面[）)]\s*$/, '')
    .trim();
}

export function getPositionFlow(position?: JobPosition) {
  const configured = normalizeRecruitingStages(position?.recruitingStages || []);
  const flow = configured.length ? configured : DEFAULT_RECRUITING_FLOW;
  // 岗位级“是否启用AI面试”是正式流程配置的一部分：明确关闭时，
  // 新进入流程的候选人直接跳过 AI面试节点；已经进入流程的候选人仍使用自己的流程快照。
  const effectiveFlow = position?.aiInterviewEnabled === false
    ? flow.filter((label) => canonicalizeRecruitingStage(label) !== 'AI面试')
    : flow;
  return expandRecruitingStagesForRuntime(effectiveFlow);
}

export function broadStageFromLabel(label: string): BroadPipelineStage {
  const raw = cleanStageLabel(label);
  const canonical = canonicalizeRecruitingStage(raw);
  const value = raw.toLowerCase();
  if (/淘汰|不通过|拒绝|终止|reject/.test(value)) return 'rejected';
  if (/已完成|归档|complete/.test(value)) return 'completed';
  if (canonical === '待入职' || /待入职|onboard/.test(value)) return 'completed';
  if (canonical === 'Offer') return 'offer';
  if (canonical === '业务部门简历筛选') return 'business_review';
  if (canonical === '业务部门面试') return 'business_round2';
  if (canonical === 'AI面试') return 'ai_interview';
  if (canonical === 'HR面试') return 'hr_round1';
  return 'screening';
}

export function stageColorClass(labelOrStage: string) {
  const stage = (['screening','ai_interview','hr_round1','business_review','business_round2','offer','completed','rejected'] as string[]).includes(labelOrStage)
    ? labelOrStage as BroadPipelineStage
    : broadStageFromLabel(labelOrStage);
  const map: Record<BroadPipelineStage, string> = {
    screening: 'border-slate-200 bg-slate-50/80 text-slate-700',
    ai_interview: 'border-slate-200 bg-slate-50/80 text-indigo-700',
    hr_round1: 'border-slate-200 bg-slate-50/80 text-blue-700',
    business_review: 'border-slate-200 bg-slate-50/80 text-cyan-700',
    business_round2: 'border-slate-200 bg-slate-50/80 text-amber-700',
    offer: 'border-slate-200 bg-slate-50/80 text-rose-700',
    completed: 'border-slate-200 bg-slate-50/80 text-emerald-700',
    rejected: 'border-slate-200 bg-slate-50/80 text-red-700'
  };
  return map[stage];
}

export function stageTypeFromLabel(label: string): InterviewStageType | null {
  const broad = broadStageFromLabel(label);
  if (broad === 'ai_interview') return 'ai';
  if (broad === 'hr_round1') return 'hr';
  if (broad === 'business_round2') return 'business';
  return null;
}

export function roundFromStageLabel(label: string) {
  const matched = label.match(/[（(](一面|二面|三面|四面|五面|六面|七面|八面|九面|十面|第?\d+面)[）)]/);
  if (matched?.[1]) return matched[1].replace(/^第/, '');
  const explicit = label.match(/(一面|二面|三面|四面|五面|六面|七面|八面|九面|十面)/);
  if (explicit?.[1]) return explicit[1];
  const broad = broadStageFromLabel(label);
  if (broad === 'business_round2') return '二面';
  return '一面';
}

export function recordStageType(record: InterviewRecord): InterviewStageType {
  return record.interviewStageType || (record.interviewerRole === '业务面试官' ? 'business' : record.interviewerRole === 'AI面试官' ? 'ai' : 'hr');
}

export function stageLabelForRecord(record: InterviewRecord, flow: string[]) {
  const type = recordStageType(record);
  const round = record.interviewRound || '';
  const targetBroad = type === 'ai' ? 'ai_interview' : type === 'business' ? 'business_round2' : 'hr_round1';
  const sameType = flow.filter(label => broadStageFromLabel(label) === targetBroad);
  if (type === 'ai') return sameType[0] || flow[0];
  const sameRound = sameType.find(label => round && roundFromStageLabel(label) === round);
  return sameRound || sameType[0] || flow.find(label => broadStageFromLabel(label) === targetBroad) || flow[0];
}

export function initialStageLabel(candidate: Candidate, position: JobPosition | undefined, records: InterviewRecord[], stored?: CandidatePipelineState) {
  const flow = getCandidateFlow(candidate, position);
  const latest = records
    .filter((record) => record.candidateId === candidate.id && record.status !== 'cancelled')
    .sort((a, b) => (b.interviewTime || '').localeCompare(a.interviewTime || ''))[0];
  if (stored?.stageLabel) {
    if (['已完成','已淘汰'].includes(stored.stageLabel)) return stored.stageLabel;
    let storedLabel = stored.stageLabel;
    if (!flow.includes(storedLabel)) {
      const storedCanonical = canonicalizeRecruitingStage(storedLabel);
      const storedRound = /面/.test(storedLabel) ? roundFromStageLabel(storedLabel) : '';
      storedLabel = flow.find(label => canonicalizeRecruitingStage(label) === storedCanonical && (!storedRound || roundFromStageLabel(label) === storedRound))
        || flow.find(label => canonicalizeRecruitingStage(label) === storedCanonical)
        || storedLabel;
    }
    if (flow.includes(storedLabel)) {
      // 日历/业务端可能在“面试记录”页面保持挂载时创建新面试；此时本地 pipeline 仍是上一个节点。
      // 只允许一个“仍在进行”的面试记录把陈旧流程向前纠正，绝不允许旧记录把流程倒退。
      if (latest && ['candidate-confirming','scheduled','rescheduled','change-requested','feedback-pending'].includes(latest.status)) {
        const recordLabel = stageLabelForRecord(latest, flow);
        const storedIndex = flow.indexOf(storedLabel);
        const recordIndex = flow.indexOf(recordLabel);
        if (storedIndex >= 0 && recordIndex > storedIndex) return recordLabel;
      }
      return storedLabel;
    }
  }
  if (candidate.status === 'rejected') return '已淘汰';
  if (candidate.status === 'onboarded' || candidate.status === 'archived') return '已完成';
  if (candidate.status === 'offer') return flow.find((stage) => broadStageFromLabel(stage) === 'offer') || 'Offer';
  if (latest) {
    // Do not pre-advance completed records here. A confirmed result is advanced by the workflow effect,
    // which can enforce manual > AI > workflow priority and create the next interview invite when needed.
    return stageLabelForRecord(latest, flow);
  }
  return flow[0] || '简历筛选';
}

export function nextFlowStageLabel(currentLabel: string, position?: JobPosition) {
  const flow = getPositionFlow(position);
  let index = flow.indexOf(currentLabel);
  if (index < 0) {
    const canonical = canonicalizeRecruitingStage(currentLabel);
    index = flow.findIndex(label => canonicalizeRecruitingStage(label) === canonical);
  }
  if (index < 0) return flow[0] || currentLabel;
  return flow[Math.min(index + 1, flow.length - 1)];
}

export function nextCandidateFlowStageLabel(currentLabel:string,candidate:Candidate,position?:JobPosition){
  const flow=getCandidateFlow(candidate,position);let index=flow.indexOf(currentLabel);
  if(index<0){const canonical=canonicalizeRecruitingStage(currentLabel);index=flow.findIndex(label=>canonicalizeRecruitingStage(label)===canonical);}
  if(index<0)return flow[0]||currentLabel;return flow[Math.min(index+1,flow.length-1)];
}

export function canAuthorityOverride(existing: CandidatePipelineState | undefined, nextAuthority: PipelineAuthority) {
  if (!existing?.authority) return true;
  return AUTHORITY_WEIGHT[nextAuthority] >= AUTHORITY_WEIGHT[existing.authority];
}

export function shouldWorkflowAdvance(existing: CandidatePipelineState | undefined, completedStageLabel: string) {
  if (!existing) return true;
  if (existing.authority === 'manual' && existing.stageLabel && cleanStageLabel(existing.stageLabel) !== cleanStageLabel(completedStageLabel)) return false;
  return true;
}

export function evaluationForRecord(record: InterviewRecord, evaluations: InterviewEvaluation[]) {
  const eventId = record.eventId || record.id.replace(/^record-/, '');
  return evaluations.find((item) => item.eventId === eventId);
}

export function recordHasFinalHumanDecision(record: InterviewRecord, evaluations: InterviewEvaluation[]) {
  if (recordStageType(record) === 'ai') return record.status === 'completed' && ['passed','rejected'].includes(record.result);
  const evaluation = evaluationForRecord(record, evaluations);
  return record.status === 'completed' && Boolean(evaluation?.humanConfirmed || record.feedbackConfirmedAt) && ['passed','rejected'].includes(record.result);
}

export function inferDepartmentInterviewerIds(position: JobPosition | undefined, organization: OrganizationSettings, stageType: InterviewStageType) {
  const active = organization.members.filter((member) => member.employmentStatus === 'active' && member.canInterview !== false);
  if (stageType === 'ai') return [];
  const departmentById = new Map(organization.departments.map((department) => [department.id, department]));
  if (stageType === 'hr') {
    const hrIds = organization.departments.filter((department) => /人力|招聘|hr/i.test(department.name)).map((department) => department.id);
    return active.filter((member) => hrIds.includes(member.departmentId) || /hr|招聘/i.test(member.title)).map((member) => member.id);
  }
  const text = `${position?.department || ''} ${position?.title || ''}`.toLowerCase();
  const keywordGroups = [
    ['产品','product'], ['研发','技术','后端','前端','架构','算法','tech','java','go','ai'], ['增长','运营'], ['销售','市场','商务'], ['财务'], ['法务']
  ];
  const group = keywordGroups.find((items) => items.some((keyword) => text.includes(keyword)));
  const matchingDepartments = organization.departments.filter((department) => {
    const name = department.name.toLowerCase();
    if (position?.department && (name.includes(position.department.toLowerCase()) || position.department.toLowerCase().includes(name))) return true;
    return group ? group.some((keyword) => name.includes(keyword)) : false;
  });
  const matchingIds = new Set<string>();
  matchingDepartments.forEach((department) => {
    matchingIds.add(department.id);
    organization.departments.filter((child) => child.parentId === department.id).forEach((child) => matchingIds.add(child.id));
    if (department.parentId) matchingIds.add(department.parentId);
  });
  const matched = active.filter((member) => matchingIds.has(member.departmentId));
  if (matched.length) return matched.map((member) => member.id);
  return active.filter((member) => !/hr|招聘/i.test(`${departmentById.get(member.departmentId)?.name || ''} ${member.title}`)).map((member) => member.id);
}

export function pickAvailableInterviewerIds(position: JobPosition | undefined, organization: OrganizationSettings, stageType: InterviewStageType, preferredIds: string[] = []) {
  const eligible = inferDepartmentInterviewerIds(position, organization, stageType);
  const preferred = preferredIds.filter((id) => eligible.includes(id));
  return preferred.length ? preferred : eligible;
}
