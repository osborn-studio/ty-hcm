/* 招聘演示副本，已适配虚构数据与本地运行。 */
export type InterviewProcessLogSource = 'manual' | 'ai' | 'workflow' | 'system';
export type InterviewProcessLogStatus = 'success' | 'waiting' | 'warning' | 'info';

export interface InterviewProcessLogEntry {
  id: string;
  createdAt: string;
  source: InterviewProcessLogSource;
  status: InterviewProcessLogStatus;
  action: string;
  candidateId?: string;
  candidateName?: string;
  positionTitle?: string;
  fromStage?: string;
  toStage?: string;
  reason?: string;
  detail?: string;
  runId?: string;
  actor?: string;
}

export const INTERVIEW_PROCESS_LOG_STORAGE_KEY = 's_ai_interview_process_logs_v1';
export const INTERVIEW_PROCESS_LOG_CHANGED_EVENT = 's-ai-interview:process-log-changed';

const INITIAL_PROCESS_LOGS: InterviewProcessLogEntry[] = [
  {
    id: 'log-demo-workflow-001',
    createdAt: '2026-08-14T09:42:00.000Z',
    source: 'workflow',
    status: 'success',
    action: '自动进入业务部门简历筛选',
    candidateId: 'cand_demo_03',
    candidateName: '样例03',
    positionTitle: '高级产品经理 (千万级日活方向)',
    fromStage: 'HR面试（一面）',
    toStage: '业务部门简历筛选',
    reason: 'HR 一面已提交人工评价并确认通过，岗位流程的下一节点为业务部门简历筛选。',
    detail: '候选人已同步到业务部门招聘工作台。',
    actor: '系统'
  },
  {
    id: 'log-demo-manual-001',
    createdAt: '2026-08-14T09:30:00.000Z',
    source: 'manual',
    status: 'success',
    action: 'HR 完成面试排期',
    candidateId: 'cand_demo_11',
    candidateName: '样例25',
    positionTitle: '高级产品经理 (千万级日活方向)',
    fromStage: 'HR简历筛选',
    toStage: 'HR面试（一面）',
    reason: 'HR 根据岗位流程模板为候选人安排了首轮面试。',
    detail: '已通知候选人及本轮面试官。',
    actor: '演示成员01'
  }
];

function isVisibleInterviewProcessLog(item: InterviewProcessLogEntry) {
  if (item.source === 'ai') return false;
  const text = [item.action, item.fromStage, item.toStage, item.reason, item.detail, item.actor]
    .filter(Boolean)
    .join(' ');
  return !/AI\s*面试/i.test(text);
}

function canUseStorage() {
  return typeof window !== 'undefined' && typeof window.localStorage !== 'undefined';
}

export function readInterviewProcessLogs(): InterviewProcessLogEntry[] {
  if (!canUseStorage()) return INITIAL_PROCESS_LOGS;
  try {
    const raw = window.localStorage.getItem(INTERVIEW_PROCESS_LOG_STORAGE_KEY);
    if (!raw) {
      window.localStorage.setItem(INTERVIEW_PROCESS_LOG_STORAGE_KEY, JSON.stringify(INITIAL_PROCESS_LOGS));
      return INITIAL_PROCESS_LOGS;
    }
    const parsed = JSON.parse(raw) as InterviewProcessLogEntry[];
    const visible = parsed.filter(isVisibleInterviewProcessLog);
    if (visible.length !== parsed.length) {
      window.localStorage.setItem(INTERVIEW_PROCESS_LOG_STORAGE_KEY, JSON.stringify(visible));
    }
    return visible;
  } catch {
    return INITIAL_PROCESS_LOGS;
  }
}

export function writeInterviewProcessLogs(logs: InterviewProcessLogEntry[]) {
  if (!canUseStorage()) return;
  window.localStorage.setItem(INTERVIEW_PROCESS_LOG_STORAGE_KEY, JSON.stringify(logs.filter(isVisibleInterviewProcessLog).slice(0, 1200)));
  window.dispatchEvent(new CustomEvent(INTERVIEW_PROCESS_LOG_CHANGED_EVENT));
}

export function appendInterviewProcessLog(entry: Omit<InterviewProcessLogEntry, 'id' | 'createdAt'> & { id?: string; createdAt?: string }) {
  const next: InterviewProcessLogEntry = {
    ...entry,
    id: entry.id || `process-log-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
    createdAt: entry.createdAt || new Date().toISOString()
  };
  const logs = readInterviewProcessLogs();
  writeInterviewProcessLogs([next, ...logs]);
  return next;
}

export function resetInterviewProcessLogs() {
  writeInterviewProcessLogs(INITIAL_PROCESS_LOGS);
}
