import { Candidate, JobPosition } from '../../types';
import { INITIAL_INTERVIEW_RECORDS, RECORDS_STORAGE_KEY } from './interview-data';
import { InterviewRecord } from './interview-types';
import {
  broadStageFromLabel, cleanStageLabel, getPositionFlow, roundFromStageLabel, stageTypeFromLabel
} from './interview-flow-utils';

const PIPELINE_STORAGE_KEY = 's_ai_candidate_pipeline_v1';
const PIPELINE_HISTORY_STORAGE_KEY = 's_ai_candidate_pipeline_history_v1';

function readStorage<T>(key: string, fallback: T): T {
  try { const raw = localStorage.getItem(key); return raw ? JSON.parse(raw) as T : fallback; } catch { return fallback; }
}
function writeStorage<T>(key: string, value: T) { localStorage.setItem(key, JSON.stringify(value)); }

export function firstInterviewFlowStage(position: JobPosition) {
  const flow = getPositionFlow(position);
  const screeningIndex = flow.findIndex((label) => broadStageFromLabel(label) === 'screening');
  const start = screeningIndex >= 0 ? screeningIndex + 1 : 0;
  return flow.slice(start).find((label) => Boolean(stageTypeFromLabel(label))) || flow[start] || flow[0] || 'HR面试（一面）';
}

export function advanceCandidatesToInterview(candidates: Candidate[], position: JobPosition, sourceLabel: string) {
  const targetStage = firstInterviewFlowStage(position);
  const targetBroad = broadStageFromLabel(targetStage);
  const stageType = stageTypeFromLabel(targetStage);
  const now = new Date().toISOString();
  const pipeline = readStorage<Record<string, any>>(PIPELINE_STORAGE_KEY, {});
  const history = readStorage<any[]>(PIPELINE_HISTORY_STORAGE_KEY, []);
  const records = readStorage<InterviewRecord[]>(RECORDS_STORAGE_KEY, INITIAL_INTERVIEW_RECORDS);
  const createdRecords: InterviewRecord[] = [];
  const historyEntries: any[] = [];

  const updatedCandidates = candidates.map((candidate) => {
    const from = pipeline[candidate.id] || {
      stage: 'screening',
      stageLabel: getPositionFlow(position).find((label) => broadStageFromLabel(label) === 'screening') || '简历筛选',
      updatedAt: now,
      note: '候选人进入统一推进前状态',
      authority: 'manual'
    };
    const to = {
      ...from,
      stage: targetBroad,
      stageLabel: targetStage,
      updatedAt: now,
      note: `${sourceLabel}：简历筛选通过并统一推进到 ${targetStage}`,
      authority: 'manual',
      manualOverrideAt: now
    };
    pipeline[candidate.id] = to;
    historyEntries.push({
      id: `hist-batch-${candidate.id}-${Date.now()}-${Math.random().toString(36).slice(2,6)}`,
      candidateId: candidate.id,
      candidateName: candidate.name,
      from,
      to,
      action: `${sourceLabel}统一推进：${from.stageLabel || '简历筛选'} → ${targetStage}`,
      authority: 'manual',
      createdAt: now
    });

    if (stageType) {
      const round = roundFromStageLabel(targetStage);
      const existing = records.find((record) =>
        record.candidateId === candidate.id &&
        record.interviewStageType === stageType &&
        record.interviewRound === round &&
        ['candidate-confirming','scheduled','rescheduled','feedback-pending'].includes(record.status)
      );
      if (!existing) {
        const id = `record-batch-${candidate.id}-${Date.now()}-${Math.random().toString(36).slice(2,6)}`;
        createdRecords.push({
          id,
          candidateId: candidate.id,
          candidateName: candidate.name,
          source: sourceLabel,
          positionTitle: position.title,
          interviewRound: round,
          interviewer: stageType === 'ai' ? '世纪云猎 AI 面试官' : '待候选人选时后自动分配',
          interviewerRole: stageType === 'business' ? '业务面试官' : stageType === 'ai' ? 'AI面试官' : 'HR',
          interviewTime: '待候选人选择',
          durationMinutes: stageType === 'business' ? 60 : 45,
          status: 'candidate-confirming',
          result: 'none',
          aiSummaryStatus: 'pending',
          interviewStageType: stageType,
          feedbackRequired: false,
          candidateInviteLink: `#/candidate-interview?token=batch-${candidate.id}-${Date.now()}&candidateId=${encodeURIComponent(candidate.id)}&positionId=${encodeURIComponent(position.id)}&interviewType=${stageType}&round=${encodeURIComponent(round)}`
        });
      }
    }

    const relation = {
      positionId: position.id,
      positionTitle: position.title,
      department: position.department,
      location: position.location,
      aiScore: candidate.aiResumeScore || candidate.matchScore,
      matchRate: candidate.matchScore,
      stageStatus: cleanStageLabel(targetStage),
      owner: 'HR',
      updatedTime: new Date().toLocaleDateString()
    };
    return {
      ...candidate,
      position: position.title,
      status: 'interview' as const,
      hasInterviewHistory: true,
      updateTime: new Date().toLocaleDateString(),
      positionRelations: [relation, ...(candidate.positionRelations || []).filter((item) => item.positionId !== position.id)]
    };
  });

  writeStorage(PIPELINE_STORAGE_KEY, pipeline);
  writeStorage(PIPELINE_HISTORY_STORAGE_KEY, [...historyEntries, ...history].slice(0, 500));
  if (createdRecords.length) writeStorage(RECORDS_STORAGE_KEY, [...createdRecords, ...records]);
  window.dispatchEvent(new CustomEvent('s-ai-interview:pipeline-changed'));
  window.dispatchEvent(new CustomEvent('s-ai-interview:records-changed'));

  return { updatedCandidates, createdRecords, targetStage };
}


export function withdrawCandidatesLastProgress(candidates: Candidate[]) {
  const pipeline = readStorage<Record<string, any>>(PIPELINE_STORAGE_KEY, {});
  const history = readStorage<any[]>(PIPELINE_HISTORY_STORAGE_KEY, []);
  const records = readStorage<InterviewRecord[]>(RECORDS_STORAGE_KEY, INITIAL_INTERVIEW_RECORDS);
  const now = new Date().toISOString();
  let withdrawn = 0;
  const messages: string[] = [];

  const updatedCandidates = candidates.map((candidate) => {
    const item = history.find((entry) => entry.candidateId === candidate.id && !entry.undoneAt);
    if (!item?.from) {
      messages.push(`${candidate.name}：暂无可撤回记录`);
      return candidate;
    }
    const restored = {
      ...item.from,
      authority: 'manual',
      updatedAt: now,
      note: `HR撤回：${item.action || `${item.to?.stageLabel || ''} → ${item.from?.stageLabel || ''}`}`,
      manualOverrideAt: now
    };
    pipeline[candidate.id] = restored;
    item.undoneAt = now;
    item.undoneBy = 'HR';
    withdrawn += 1;
    messages.push(`${candidate.name}：撤回至 ${restored.stageLabel || '上一阶段'}`);

    const restoredBroad = broadStageFromLabel(restored.stageLabel || '简历筛选');
    const nextStatus: Candidate['status'] = restoredBroad === 'screening' ? 'resume_review'
      : restoredBroad === 'offer' ? 'offer'
      : restoredBroad === 'completed' ? 'onboarded'
      : restoredBroad === 'rejected' ? 'rejected'
      : 'interview';
    return { ...candidate, status: nextStatus, updateTime: new Date().toLocaleDateString() };
  });

  // 撤回后，将最近一次仍在等待/排期中的邀约取消；已完成的历史面试不删除。
  const candidateIds = new Set(candidates.map((candidate) => candidate.id));
  const nextRecords = records.map((record) => {
    if (!candidateIds.has(record.candidateId)) return record;
    if (!['candidate-confirming','scheduled','rescheduled'].includes(record.status)) return record;
    return { ...record, status: 'cancelled' as const };
  });

  writeStorage(PIPELINE_STORAGE_KEY, pipeline);
  writeStorage(PIPELINE_HISTORY_STORAGE_KEY, history);
  writeStorage(RECORDS_STORAGE_KEY, nextRecords);
  window.dispatchEvent(new CustomEvent('s-ai-interview:pipeline-changed'));
  window.dispatchEvent(new CustomEvent('s-ai-interview:records-changed'));
  return { updatedCandidates, withdrawn, messages };
}
