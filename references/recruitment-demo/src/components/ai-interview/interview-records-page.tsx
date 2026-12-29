/* 招聘演示副本，已适配虚构数据与本地运行。 */
import React, { useEffect, useMemo, useState } from 'react';
import {
  BellRing, ChevronLeft, ChevronRight, Copy, Mail, MessageSquareText, Search, Send,
  UserCheck, Video, Workflow, X, Zap, Undo2, LayoutList, Milestone, CalendarClock, Paperclip, BriefcaseBusiness, History,
  Star, Sparkles
} from 'lucide-react';
import { Candidate, JobPosition } from '../../types';
import {
  CandidateDecisionChannel, CandidateDecisionNotification, InterviewEvaluation,
  InterviewEvent, InterviewRecord, InterviewResult, InterviewStageType, InterviewStatus
} from './interview-types';
import {
  BusinessCandidateGrant, BUSINESS_CANDIDATE_GRANTS_STORAGE_KEY, BUSINESS_SHARE_AUDIT_STORAGE_KEY,
  CANDIDATE_DECISION_NOTIFICATIONS_STORAGE_KEY, INITIAL_BUSINESS_CANDIDATE_GRANTS, INITIAL_INTERVIEW_EVALUATIONS,
  INTERVIEW_EVALUATIONS_STORAGE_KEY, EVENTS_STORAGE_KEY, INITIAL_INTERVIEW_EVENTS
} from './interview-data';
import { collectInterviewBadCase, inferResumeRejectionSignals } from './bad-case-utils';
import {
  broadStageFromLabel, canAuthorityOverride, cleanStageLabel, findCandidatePosition, getPositionFlow, getCandidateFlow, refreshCandidateFlowSnapshot,
  initialStageLabel, nextCandidateFlowStageLabel, recordHasFinalHumanDecision, stageColorClass, stageLabelForRecord,
  stageTypeFromLabel, roundFromStageLabel
} from './interview-flow-utils';
import CandidateFlowBoard from './candidate-flow-board';
import InterviewReminderSettingsPanel from './interview-reminder-settings-panel';
import { appendInterviewProcessLog } from './interview-process-log';
import { stageConfigForRuntimeLabel } from './recruiting-flow-template-utils';
import { InterviewReminderItem } from './interview-reminder-engine';
import NotificationDrawer, { NotificationItem } from '../NotificationDrawer';
import { readOrganization } from './organization-data';

interface InterviewRecordsPageProps {
  records: InterviewRecord[];
  candidates: Candidate[];
  positions: JobPosition[];
  reminderCount?: number;
  reminders?: InterviewReminderItem[];
  onOpenCandidateInterviewDetail: (candidateId?: string, recordId?: string) => void;
  onUpdateRecord: (record: InterviewRecord) => void;
  onUpdateCandidate: (candidate: Candidate) => void;
  onEnterInterview?: (record: InterviewRecord) => void;
  onEditInterview?: (record: InterviewRecord) => void;
}

type PipelineStage = 'screening' | 'ai_interview' | 'hr_round1' | 'business_review' | 'business_round2' | 'offer' | 'completed' | 'rejected';
type FlowFilter = 'all' | PipelineStage;
type PipelineState = { stage: PipelineStage; stageLabel?: string; updatedAt: string; note?: string; offerSent?: boolean; authority?: 'workflow'|'ai'|'manual'; manualOverrideAt?: string };
type PipelineStore = Record<string, PipelineState>;
type PipelineHistoryEntry = {
  id: string;
  candidateId: string;
  candidateName: string;
  from: PipelineState;
  to: PipelineState;
  action: string;
  authority: 'workflow'|'ai'|'manual';
  createdAt: string;
  undoneAt?: string;
};

const PIPELINE_STORAGE_KEY = 's_ai_candidate_pipeline_v1';
const PIPELINE_HISTORY_STORAGE_KEY = 's_ai_candidate_pipeline_history_v1';
const INITIAL_DEMO_PIPELINE: Record<string, PipelineState> = {
  cand_demo_11: { stage: 'hr_round1', stageLabel: 'HR面试（一面）', updatedAt: '2026-08-14T09:30:00.000Z', note: '演示：HR从AI面试人工调整到HR面试（一面），可点击撤回', authority: 'manual', manualOverrideAt: '2026-08-14T09:30:00.000Z' }
};
const INITIAL_DEMO_PIPELINE_HISTORY: PipelineHistoryEntry[] = [{
  id: 'hist-demo-cand11', candidateId: 'cand_demo_11', candidateName: '样例25',
  from: { stage: 'ai_interview', stageLabel: 'AI面试', updatedAt: '2026-08-14T09:00:00.000Z', note: '演示撤回前状态', authority: 'workflow' },
  to: { stage: 'hr_round1', stageLabel: 'HR面试（一面）', updatedAt: '2026-08-14T09:30:00.000Z', note: '演示人工调整', authority: 'manual', manualOverrideAt: '2026-08-14T09:30:00.000Z' },
  action: '演示：AI面试 → HR面试（一面）', authority: 'manual', createdAt: '2026-08-14T09:30:00.000Z'
}];

const FLOW_FILTER_OPTIONS: Array<{ value: FlowFilter; label: string }> = [
  { value: 'all', label: '全部候选人' },
  { value: 'screening', label: '简历筛选' },
  { value: 'ai_interview', label: 'AI面试' },
  { value: 'hr_round1', label: 'HR面试' },
  { value: 'business_review', label: '业务筛选' },
  { value: 'business_round2', label: '业务面试' },
  { value: 'offer', label: 'Offer' },
  { value: 'completed', label: '已完成' },
  { value: 'rejected', label: '已淘汰' }
];

const STATUS_LABEL_MAP: Record<InterviewStatus, string> = {
  scheduled: '待面试', 'candidate-confirming': '待候选人选时', 'feedback-pending': '待反馈',
  completed: '已完成', cancelled: '已取消', rescheduled: '已改期', 'change-requested': '申请改期'
};
const RESULT_LABEL_MAP: Record<InterviewResult, string> = { passed: '通过', pending: '待反馈', rejected: '不通过', none: '未确认' };
const STAGE_LABEL_MAP: Record<InterviewStageType, string> = { hr: 'HR面试', business: '业务面试', ai: 'AI面试' };
const stageFromRecord = (record: InterviewRecord): InterviewStageType => record.interviewStageType || (record.interviewerRole === '业务面试官' ? 'business' : record.interviewerRole === 'AI面试官' ? 'ai' : 'hr');
const stageClass = (stage: InterviewStageType) => stage === 'hr' ? 'border-blue-100 bg-blue-50 text-blue-700' : stage === 'business' ? 'border-amber-100 bg-amber-50 text-amber-700' : 'border-violet-100 bg-violet-50 text-violet-700';
const statusClass = (status: InterviewStatus) => status === 'completed' ? 'bg-emerald-50 text-emerald-700' : status === 'feedback-pending' ? 'bg-orange-50 text-orange-700' : status === 'cancelled' ? 'bg-slate-100 text-slate-500' : 'bg-blue-50 text-blue-700';
const resultClass = (result: InterviewResult) => result === 'passed' ? 'bg-emerald-50 text-emerald-700' : result === 'rejected' ? 'bg-rose-50 text-rose-700' : result === 'pending' ? 'bg-amber-50 text-amber-700' : 'bg-slate-100 text-slate-400';

function readStorage<T>(key: string, fallback: T): T { try { const raw = localStorage.getItem(key); return raw ? JSON.parse(raw) as T : fallback; } catch { return fallback; } }
function writeStorage<T>(key: string, value: T) { localStorage.setItem(key, JSON.stringify(value)); }
function evaluationFor(record: InterviewRecord, evaluations: InterviewEvaluation[]) { const eventId = record.eventId || record.id.replace(/^record-/, ''); return evaluations.find(item => item.eventId === `${eventId}:${record.candidateId}`) || evaluations.find(item => item.eventId === eventId && item.candidateId === record.candidateId) || evaluations.find(item => item.eventId === eventId); }
function latestRecord(candidateId: string, records: InterviewRecord[]) { return records.filter(r => r.candidateId === candidateId && r.status !== 'cancelled').sort((a,b)=>(b.interviewTime||'').localeCompare(a.interviewTime||''))[0]; }
function latestRecordOf(candidateId: string, records: InterviewRecord[], type: InterviewStageType) { return records.filter(r => r.candidateId===candidateId && stageFromRecord(r)===type && r.status!=='cancelled').sort((a,b)=>(b.interviewTime||'').localeCompare(a.interviewTime||''))[0]; }
function displayFlowStageLabel(label:string){ const broad=broadStageFromLabel(label); if(broad==='screening') return 'HR简历筛选'; if(broad==='business_review') return '业务简历筛选'; if(broad==='hr_round1') return 'HR面试'; if(broad==='business_round2') return '业务面试'; if(broad==='ai_interview') return 'AI面试'; return label; }
function nowLabel(){return new Date().toLocaleString('zh-CN',{hour12:false});}
async function copyText(text:string){try{if(navigator.clipboard&&window.isSecureContext){await navigator.clipboard.writeText(text);return true;}}catch{}try{const a=document.createElement('textarea');a.value=text;a.style.position='fixed';a.style.opacity='0';document.body.appendChild(a);a.select();const ok=document.execCommand('copy');a.remove();return ok;}catch{return false;}}

function deriveStage(candidate: Candidate, records: InterviewRecord[], store: PipelineStore): PipelineStage {
  const explicit=store[candidate.id]?.stage;
  if(explicit) return explicit;
  if(candidate.status==='rejected') return 'rejected';
  if(candidate.status==='onboarded'||candidate.status==='archived') return 'completed';
  if(candidate.status==='offer') return 'offer';
  const biz=latestRecordOf(candidate.id,records,'business');
  if(biz){if(biz.status==='completed'&&biz.result==='passed')return 'offer';return 'business_round2';}
  const hr=latestRecordOf(candidate.id,records,'hr');
  if(hr){if(hr.status==='completed'&&hr.result==='passed')return 'business_review';return 'hr_round1';}
  const ai=latestRecordOf(candidate.id,records,'ai');
  if(ai){if(ai.status==='completed'&&ai.result==='passed')return 'hr_round1';return 'ai_interview';}
  if(candidate.status==='resume_review'||candidate.status==='pending_review') return 'screening';
  return candidate.status==='interview'?'hr_round1':'screening';
}

function nextAction(candidate: Candidate, stage: PipelineStage, records: InterviewRecord[]) {
  const rec=latestRecord(candidate.id,records);
  if(stage==='screening') return '已通过简历筛选，等待发起后续面试流程';
  if(stage==='ai_interview') return rec?.status==='candidate-confirming'?'提醒候选人确认 AI 面试时间':rec?.status==='feedback-pending'?'等待 AI 评价完成':'发起 / 跟进 AI 面试';
  if(stage==='hr_round1') return rec?.status==='candidate-confirming'?'提醒候选人选择 HR 面试时间':rec?.status==='feedback-pending'?'提醒 HR 提交本轮评价':'安排 HR 面试';
  if(stage==='business_review') return '等待业务部门确认简历是否通过；通过后按该岗位设置的下一流程自动推进';
  if(stage==='business_round2') return rec?.status==='candidate-confirming'?'提醒候选人选择业务面时间':rec?.status==='feedback-pending'?'提醒业务面试官评价':'安排业务面试';
  if(stage==='offer') return '核对 Offer 并发送 / 跟进候选人确认';
  if(stage==='completed') return '流程已完成并归档';
  return '流程已终止';
}


function FeedbackModal({ record, evaluation, onClose, onSaved }: { record: InterviewRecord; evaluation?: InterviewEvaluation; onClose: () => void; onSaved: (record: InterviewRecord) => void }) {
  const stage = stageFromRecord(record);
  const canHrEvaluate = stage === 'hr';
  const [score, setScore] = useState(evaluation?.humanScore ?? evaluation?.processScore ?? 85);
  const initialResult = evaluation?.humanResult === 'passed' || evaluation?.humanResult === 'rejected'
    ? evaluation.humanResult
    : record.result === 'passed' || record.result === 'rejected' ? record.result : '';
  const [result, setResult] = useState<'passed' | 'rejected' | ''>(initialResult);
  const [text, setText] = useState(evaluation?.humanEvaluation || evaluation?.processNotes || '');
  const aiScore = evaluation?.aiScore ?? record.aiScore ?? 82;
  const aiText = evaluation?.aiEvaluation || 'AI 面试总结已生成，请本轮面试官确认最终结果。';
  const save = () => {
    if (!canHrEvaluate || !result) return;
    const now = new Date().toISOString(); const hasHumanText = Boolean(text.trim());
    const combinedScore = hasHumanText ? Math.round(score * 0.7 + aiScore * 0.3) : aiScore;
    const evaluatorLabel='HR面试官';
    const combinedEvaluation = hasHumanText ? `${evaluatorLabel}确认“${RESULT_LABEL_MAP[result]}”。人工评价：${text.trim()} AI 总结作为辅助证据。` : `${evaluatorLabel}确认“${RESULT_LABEL_MAP[result]}”。未填写人工评价，评价正文采用 AI 面试总结：${aiText}`;
    const entry: InterviewEvaluation = { eventId: record.eventId || record.id.replace(/^record-/, ''), candidateId: record.candidateId, aiScore, aiEvaluation: aiText, aiStrengths: evaluation?.aiStrengths || ['岗位相关能力具备一定证据'], aiRisks: evaluation?.aiRisks || ['仍需结合面试官结果确认'], humanScore: score, humanResult: result, humanEvaluation: hasHumanText ? text.trim() : undefined, humanConfirmed: true, humanConfirmedAt: now, processScore: score, processNotes: hasHumanText ? text.trim() : evaluation?.processNotes, aiReportGeneratedAt: evaluation?.aiReportGeneratedAt || record.reportGeneratedAt || now, combinedScore, combinedEvaluation, updatedAt: now };
    const list = readStorage<InterviewEvaluation[]>(INTERVIEW_EVALUATIONS_STORAGE_KEY, INITIAL_INTERVIEW_EVALUATIONS);
    writeStorage(INTERVIEW_EVALUATIONS_STORAGE_KEY, [entry, ...list.filter(item => item.eventId !== entry.eventId)]);
    const nextRecord={ ...record, status: 'completed' as const, result, feedbackRequired: false, feedbackConfirmedAt: now, feedbackDueAt: undefined, aiSummaryStatus: 'generated' as const, aiScore, combinedScore, combinedEvaluation, candidateNotificationStatus: 'pending' as const };
    appendInterviewProcessLog({candidateId:record.candidateId,candidateName:record.candidateName,positionTitle:record.positionTitle,source:'manual',action:'确认面试结果',reason:`人工确认${RESULT_LABEL_MAP[result]}。`,fromStage:record.interviewRound,toStage:record.interviewRound,status:'success'});
    onSaved(nextRecord);
    window.dispatchEvent(new CustomEvent('s-ai-interview:records-changed')); onClose();
  };
  return <div className="fixed inset-0 z-[270] flex items-center justify-center bg-slate-950/45 p-4"><button className="absolute inset-0" onClick={onClose}/><section className="relative w-full max-w-3xl rounded-3xl bg-white p-6 shadow-2xl"><div className="flex items-start justify-between gap-4"><div><div className="flex items-center gap-2"><span className={`rounded-full border px-3 py-1.5 text-xs font-black ${stageClass(stage)}`}>{STAGE_LABEL_MAP[stage]}</span><span className="rounded-full bg-indigo-50 px-3 py-1.5 text-xs font-black text-indigo-700">{record.interviewRound}</span></div><h2 className="mt-3 text-xl font-black text-slate-950">面试评价</h2></div><button onClick={onClose} className="rounded-xl border border-slate-200 p-2.5"><X className="h-4 w-4"/></button></div><div className="mt-5 grid gap-4 md:grid-cols-2"><section className="rounded-2xl border border-violet-100 bg-violet-50/60 p-5"><div className="flex items-center justify-between"><p className="text-sm font-black text-violet-900">AI评价</p><span className="text-2xl font-black text-violet-700">{aiScore}</span></div><p className="mt-3 text-sm leading-7 text-violet-800">{aiText}</p></section><section className="rounded-2xl border border-blue-100 bg-blue-50/40 p-5">{canHrEvaluate?<><p className="text-sm font-black text-blue-900">面试结果</p><div className="mt-3 grid grid-cols-2 gap-2">{([['passed','通过'],['rejected','不通过']] as const).map(([value,label])=><button key={value} onClick={()=>setResult(value)} className={`rounded-xl py-2.5 text-sm font-bold ${result===value?(value==='passed'?'bg-emerald-600 text-white':'bg-rose-600 text-white'):'border border-slate-200 bg-white text-slate-600'}`}>{label}</button>)}</div><label className="mt-4 flex items-center gap-2 text-sm text-slate-600">人工评分<input type="number" min={0} max={100} value={score} onChange={e=>setScore(Math.max(0,Math.min(100,Number(e.target.value)||0)))} className="h-10 w-24 rounded-lg border border-blue-100 bg-white px-2 text-center font-black"/>0–100</label><textarea value={text} onChange={e=>setText(e.target.value)} rows={5} placeholder="能力证据 / 风险 / 建议" className="mt-3 w-full resize-none rounded-xl border border-blue-100 bg-white p-3 text-sm leading-6"/><button disabled={!result} onClick={save} className="mt-3 w-full rounded-xl bg-blue-600 py-3 text-sm font-bold text-white disabled:bg-slate-300">确认结果</button></>:<div className="rounded-xl bg-white p-3 text-sm leading-6 text-slate-500">AI 面试由 AI 自动生成本轮评价。</div>}</section></div></section></div>;
}
function CandidateNotificationModal({ record, candidate, onClose, onSent }: { record: InterviewRecord; candidate?: Candidate; onClose: () => void; onSent: (record: InterviewRecord) => void }) {
  const [channels,setChannels]=useState<CandidateDecisionChannel[]>(record.candidateNotificationChannels?.length?record.candidateNotificationChannels:['email','system']);
  const result=record.result==='passed'?'passed':'rejected';
  const content=result==='passed'?`您好${record.candidateName}，恭喜您通过${record.interviewRound}面试，我们将继续与您沟通下一步流程。`:`您好${record.candidateName}，感谢您参加${record.positionTitle}的面试。综合评估后本次暂不继续推进，感谢您的时间。`;
  const toggle=(channel:CandidateDecisionChannel)=>setChannels(prev=>prev.includes(channel)?prev.filter(item=>item!==channel):[...prev,channel]);
  const send=()=>{if(!channels.length)return;const now=new Date().toISOString();const item:CandidateDecisionNotification={id:`decision-${record.id}-${Date.now()}`,recordId:record.id,candidateId:record.candidateId,candidateName:record.candidateName,result,channels,subject:result==='passed'?'面试结果通知':'面试结果反馈',content,sentAt:now};const list=readStorage<CandidateDecisionNotification[]>(CANDIDATE_DECISION_NOTIFICATIONS_STORAGE_KEY,[]);writeStorage(CANDIDATE_DECISION_NOTIFICATIONS_STORAGE_KEY,[item,...list]);onSent({...record,candidateNotificationStatus:'sent',candidateNotificationChannels:channels,candidateNotificationTemplate:content,candidateNotifiedAt:now});onClose();};
  return <div className="fixed inset-0 z-[270] flex items-center justify-center bg-slate-950/45 p-4"><button className="absolute inset-0" onClick={onClose}/><section className="relative w-full max-w-xl rounded-3xl bg-white p-5 shadow-2xl"><div className="flex items-center justify-between"><div><h2 className="text-base font-black">通知候选人</h2><p className="mt-1 text-xs text-slate-400">{candidate?.email||'候选人邮箱未录入'} · 系统站内通知</p></div><button onClick={onClose}><X className="h-4 w-4"/></button></div><div className="mt-4 flex gap-2"><button onClick={()=>toggle('email')} className={`inline-flex items-center gap-1 rounded-xl border px-3 py-2 text-xs font-bold ${channels.includes('email')?'border-blue-200 bg-blue-50 text-blue-700':'border-slate-200 text-slate-500'}`}><Mail className="h-3 w-3"/>邮件</button><button onClick={()=>toggle('system')} className={`inline-flex items-center gap-1 rounded-xl border px-3 py-2 text-xs font-bold ${channels.includes('system')?'border-blue-200 bg-blue-50 text-blue-700':'border-slate-200 text-slate-500'}`}><MessageSquareText className="h-3 w-3"/>站内通知</button></div><div className="mt-3 rounded-2xl border border-slate-200 bg-slate-50 p-4 text-xs leading-6 text-slate-600">{content}</div><button onClick={send} disabled={!channels.length} className="mt-4 inline-flex w-full items-center justify-center gap-2 rounded-xl bg-blue-600 py-2.5 text-xs font-bold text-white hover:bg-blue-700 disabled:bg-slate-300"><Send className="h-3.5 w-3.5"/>发送结果通知</button></section></div>;
}

function InterviewSituationModal({ candidate, records, evaluations, currentStage, responsibleName, onClose }: { candidate: Candidate; records: InterviewRecord[]; evaluations: InterviewEvaluation[]; currentStage: string; responsibleName: string; onClose: () => void }) {
  const interviewRecords = [...records].filter(item => item.candidateId === candidate.id && item.status !== 'cancelled').sort((a,b)=>(b.interviewTime||'').localeCompare(a.interviewTime||''));
  const latest = interviewRecords[0];
  return <div className="fixed inset-0 z-[285] flex items-center justify-center bg-slate-950/45 p-4"><button className="absolute inset-0" onClick={onClose}/><section className="relative max-h-[88vh] w-full max-w-4xl overflow-hidden rounded-3xl bg-white shadow-2xl">
    <header className="flex items-start justify-between border-b border-slate-100 px-6 py-5"><div><h2 className="text-lg font-black text-slate-950">{candidate.name} · 面试情况</h2><p className="mt-1 text-xs text-slate-500">仅用于查看候选人的面试进度、面试官与评分；候选人完整资料请进入“档案”。</p></div><button onClick={onClose} className="rounded-xl border border-slate-200 p-2 text-slate-400 hover:bg-slate-50"><X className="h-4 w-4"/></button></header>
    <div className="max-h-[calc(88vh-78px)] overflow-auto p-6">
      <div className="grid gap-3 md:grid-cols-4">
        <div className="rounded-2xl bg-slate-50 p-4"><p className="text-[11px] font-bold text-slate-400">当前流程</p><p className="mt-1 text-sm font-black text-slate-900">{displayFlowStageLabel(currentStage)}</p></div>
        <div className="rounded-2xl bg-slate-50 p-4"><p className="text-[11px] font-bold text-slate-400">当前负责人</p><p className="mt-1 text-sm font-black text-slate-900">{responsibleName}</p></div>
        <div className="rounded-2xl bg-blue-50 p-4"><p className="text-[11px] font-bold text-blue-400">简历评分</p><p className="mt-1 text-lg font-black text-blue-700">{candidate.aiResumeScore || candidate.matchScore || '—'}</p></div>
        <div className="rounded-2xl bg-indigo-50 p-4"><p className="text-[11px] font-bold text-indigo-400">最近面试评分</p><p className="mt-1 text-lg font-black text-indigo-700">{latest?.combinedScore ?? latest?.aiScore ?? candidate.aiInterviewScore ?? '—'}</p></div>
      </div>
      <div className="mt-5"><div className="flex items-center justify-between"><h3 className="text-sm font-black text-slate-900">面试记录</h3><span className="text-xs text-slate-400">共 {interviewRecords.length} 轮</span></div>
        <div className="mt-3 space-y-3">{interviewRecords.length ? interviewRecords.map(record => { const evaluation=evaluationFor(record,evaluations); return <div key={record.id} className="rounded-2xl border border-slate-200 p-4">
          <div className="flex flex-wrap items-center justify-between gap-3"><div className="flex flex-wrap items-center gap-2"><span className={`rounded-lg border px-2 py-1 text-xs font-black ${stageClass(stageFromRecord(record))}`}>{STAGE_LABEL_MAP[stageFromRecord(record)]}</span><b className="text-sm text-slate-900">{record.interviewRound}</b><span className={`rounded-full px-2 py-1 text-xs font-bold ${statusClass(record.status)}`}>{STATUS_LABEL_MAP[record.status]}</span>{record.result!=='none'&&<span className={`rounded-full px-2 py-1 text-xs font-bold ${resultClass(record.result)}`}>{RESULT_LABEL_MAP[record.result]}</span>}</div><div className="flex items-center gap-2"><span className="text-xs text-slate-400">AI {record.aiScore ?? evaluation?.aiScore ?? '—'}</span><span className="text-xs font-black text-blue-700">综合 {record.combinedScore ?? evaluation?.combinedScore ?? '—'}</span></div></div>
          <div className="mt-3 grid gap-2 text-xs text-slate-500 sm:grid-cols-3"><p>面试时间：<b className="text-slate-800">{record.interviewTime || '待确认'}</b></p><p>面试官：<b className="text-slate-800">{record.interviewer || '待分配'}</b></p><p>方式：<b className="text-slate-800">{record.meetingMode==='offline'?'线下面试':'在线视频'}</b></p></div>
          {(record.combinedEvaluation || evaluation?.combinedEvaluation || evaluation?.aiEvaluation) && <div className="mt-3 rounded-xl bg-slate-50 p-3 text-xs leading-6 text-slate-600">{record.combinedEvaluation || evaluation?.combinedEvaluation || evaluation?.aiEvaluation}</div>}
        </div>; }) : <div className="rounded-2xl border border-dashed border-slate-200 bg-slate-50 p-8 text-center text-sm text-slate-400">暂无面试记录</div>}</div>
      </div>
    </div>
  </section></div>;
}

export default function InterviewRecordsPage({ records, candidates, positions, reminderCount = 0, reminders = [], onOpenCandidateInterviewDetail, onUpdateRecord, onUpdateCandidate, onEnterInterview, onEditInterview }: InterviewRecordsPageProps) {
  const [keyword,setKeyword]=useState('');
  const [positionFilter,setPositionFilter]=useState('all');
  const [stageFilter,setStageFilter]=useState<FlowFilter>('all');
  const [pipeline,setPipeline]=useState<PipelineStore>(()=>readStorage(PIPELINE_STORAGE_KEY,{}));
  const [viewMode,setViewMode]=useState<'list'|'flow'>(()=>readStorage<'list'|'flow'>('s_ai_interview_records_view_v1','list'));
  const [pipelineHistory,setPipelineHistory]=useState<PipelineHistoryEntry[]>(()=>readStorage(PIPELINE_HISTORY_STORAGE_KEY,[]));
  const [selected,setSelected]=useState<Set<string>>(new Set());
  const [toast,setToast]=useState('');
  const [page,setPage]=useState(1);
  const pageSize=12;
  const [evaluations,setEvaluations]=useState<InterviewEvaluation[]>(()=>readStorage(INTERVIEW_EVALUATIONS_STORAGE_KEY,INITIAL_INTERVIEW_EVALUATIONS));
  const [feedbackModal,setFeedbackModal]=useState<{record:InterviewRecord;evaluation?:InterviewEvaluation}|null>(null);
  const [notifyRecord,setNotifyRecord]=useState<InterviewRecord|null>(null);
  const [configPanel,setConfigPanel]=useState<'reminder'|null>(null);
  const [focusedCandidateId,setFocusedCandidateId]=useState('');
  const [calendarEvents,setCalendarEvents]=useState(()=>readStorage(EVENTS_STORAGE_KEY,INITIAL_INTERVIEW_EVENTS));
  const [attachmentEvent,setAttachmentEvent]=useState<InterviewEvent|null>(null);
  const [positionHistoryCandidate,setPositionHistoryCandidate]=useState<Candidate|null>(null);
  const [withdrawConfirm,setWithdrawConfirm]=useState<{candidateIds:string[];label:string}|null>(null);
  const [scoreDetailCandidate,setScoreDetailCandidate]=useState<Candidate|null>(null);
  const [aiReportRecord,setAiReportRecord]=useState<InterviewRecord|null>(null);
  const [pinnedCandidates,setPinnedCandidates]=useState<string[]>(()=>readStorage('s_ai_interview_pinned_candidates_v1',[]));
  const [reminderCenterOpen,setReminderCenterOpen]=useState(false);
  const [readReminderIds,setReadReminderIds]=useState<string[]>(()=>readStorage('s_ai_interview_reminder_read_v1',[]));
  const [businessGrants,setBusinessGrants]=useState<BusinessCandidateGrant[]>(()=>readStorage(BUSINESS_CANDIDATE_GRANTS_STORAGE_KEY,INITIAL_BUSINESS_CANDIDATE_GRANTS));
  const [organization,setOrganization]=useState(()=>readOrganization());
  const [shareDialog,setShareDialog]=useState<{candidateIds:string[]}|null>(null);
  const [shareReviewerId,setShareReviewerId]=useState('');

  useEffect(()=>{writeStorage(PIPELINE_STORAGE_KEY,pipeline);window.dispatchEvent(new CustomEvent('s-ai-interview:pipeline-changed'));},[pipeline]);
  useEffect(()=>{writeStorage('s_ai_interview_records_view_v1',viewMode);},[viewMode]);
  useEffect(()=>{writeStorage(PIPELINE_HISTORY_STORAGE_KEY,pipelineHistory);},[pipelineHistory]);
  useEffect(()=>{writeStorage('s_ai_interview_pinned_candidates_v1',pinnedCandidates);},[pinnedCandidates]);
  useEffect(()=>{writeStorage('s_ai_interview_reminder_read_v1',readReminderIds);},[readReminderIds]);
  useEffect(()=>{const sync=()=>{setEvaluations(readStorage(INTERVIEW_EVALUATIONS_STORAGE_KEY,INITIAL_INTERVIEW_EVALUATIONS));setCalendarEvents(readStorage(EVENTS_STORAGE_KEY,INITIAL_INTERVIEW_EVENTS));setBusinessGrants(readStorage(BUSINESS_CANDIDATE_GRANTS_STORAGE_KEY,INITIAL_BUSINESS_CANDIDATE_GRANTS));setOrganization(readOrganization());};window.addEventListener('storage',sync);window.addEventListener('s-ai-interview:records-changed',sync);window.addEventListener('s-ai-interview:calendar-changed',sync);window.addEventListener('s-ai-interview:business-shares-changed',sync);window.addEventListener('s-ai-organization:changed',sync);return()=>{window.removeEventListener('storage',sync);window.removeEventListener('s-ai-interview:records-changed',sync);window.removeEventListener('s-ai-interview:calendar-changed',sync);window.removeEventListener('s-ai-interview:business-shares-changed',sync);window.removeEventListener('s-ai-organization:changed',sync);};},[]);
  useEffect(()=>{const focus=(event:Event)=>{const detail=(event as CustomEvent<{candidateId?:string;candidateName?:string;stageLabel?:string}>).detail||{};setKeyword('');setStageFilter('all');setPositionFilter('all');setPage(1);if(detail.candidateId){setFocusedCandidateId(detail.candidateId);window.setTimeout(()=>document.getElementById(`interview-row-${detail.candidateId}`)?.scrollIntoView({behavior:'smooth',block:'center'}),120);window.setTimeout(()=>setFocusedCandidateId(''),2600);}};window.addEventListener('s-ai-interview:focus-candidate',focus);return()=>window.removeEventListener('s-ai-interview:focus-candidate',focus);},[]);

  const positionFor=(candidate:Candidate)=>findCandidatePosition(candidate,positions);
  const businessReviewers=organization.members.filter(member=>member.employmentStatus==='active'&&Boolean(member.phone)&&Boolean(member.permissions?.businessReview)&&!member.permissions?.manageOrganization);
  const departmentName=(departmentId:string)=>organization.departments.find(department=>department.id===departmentId)?.name||'未设置部门';
  const grantForCandidate=(candidateId:string)=>businessGrants.find(grant=>grant.candidateId===candidateId);
  const openBusinessGrant=(candidateIds:string[])=>{const current=candidateIds.length===1?grantForCandidate(candidateIds[0]):undefined;setShareReviewerId(current?.reviewerId||businessReviewers[0]?.id||'');setShareDialog({candidateIds});};
  const confirmBusinessGrant=()=>{if(!shareDialog)return;const reviewer=businessReviewers.find(member=>member.id===shareReviewerId);if(!reviewer||!reviewer.phone){setToast('请先在组织架构为业务人员配置姓名、手机号和业务简历筛选权限');return;}const now=new Date().toISOString();const ids=new Set(shareDialog.candidateIds);const additions=shareDialog.candidateIds.map(candidateId=>{const candidate=candidates.find(item=>item.id===candidateId);const position=candidate?positionFor(candidate):undefined;return {id:`grant-${candidateId}-${reviewer.id}-${Date.now()}`,candidateId,positionId:position?.id,reviewerId:reviewer.id,reviewerName:reviewer.name,reviewerPhone:reviewer.phone!,departmentId:reviewer.departmentId,departmentName:departmentName(reviewer.departmentId),pushedBy:'招聘 HR',pushedAt:now};});const next=[...additions,...businessGrants.filter(grant=>!ids.has(grant.candidateId))];setBusinessGrants(next);writeStorage(BUSINESS_CANDIDATE_GRANTS_STORAGE_KEY,next);const audit=readStorage<any[]>(BUSINESS_SHARE_AUDIT_STORAGE_KEY,[]);writeStorage(BUSINESS_SHARE_AUDIT_STORAGE_KEY,[...additions.map(grant=>({id:`audit-${grant.id}`,targetType:'candidate',targetId:grant.candidateId,action:'assign',reviewerId:grant.reviewerId,reviewerName:grant.reviewerName,departmentId:grant.departmentId,departmentName:grant.departmentName,operator:'招聘 HR',createdAt:now})),...audit].slice(0,200));shareDialog.candidateIds.forEach(candidateId=>{const candidate=candidates.find(item=>item.id===candidateId);if(candidate)appendInterviewProcessLog({source:'manual',status:'success',action:'HR指定业务查阅人',candidateId,candidateName:candidate.name,positionTitle:positionFor(candidate)?.title||candidate.position,reason:`HR将该简历指定推送给 ${reviewer.name}。`,detail:`权限限定为 ${departmentName(reviewer.departmentId)} / ${reviewer.name}，其他部门及未指定人员不可查看。`,actor:'招聘 HR'});});window.dispatchEvent(new CustomEvent('s-ai-interview:business-shares-changed'));setShareDialog(null);setSelected(new Set());setToast(`已指定 ${departmentName(reviewer.departmentId)} · ${reviewer.name} 查阅 ${additions.length} 份简历`);};
  const revokeBusinessGrant=()=>{if(!shareDialog)return;const ids=new Set(shareDialog.candidateIds);const removed=businessGrants.filter(grant=>ids.has(grant.candidateId));const next=businessGrants.filter(grant=>!ids.has(grant.candidateId));setBusinessGrants(next);writeStorage(BUSINESS_CANDIDATE_GRANTS_STORAGE_KEY,next);window.dispatchEvent(new CustomEvent('s-ai-interview:business-shares-changed'));setShareDialog(null);setToast(`已撤回 ${removed.length} 份简历的业务查阅权限`);};
  const flowFor=(candidate:Candidate)=>getCandidateFlow(candidate,positionFor(candidate));
  const stageLabelOf=(candidate:Candidate)=>{
    const ownRecords=records.filter(record=>record.candidateId===candidate.id);
    const stored=pipeline[candidate.id];
    if(candidate.id.startsWith('cand_demo_')&&!ownRecords.length){
      const flow=flowFor(candidate);const n=Number(candidate.id.slice(-2))||1;
      if(candidate.status==='offer')return flow.find(label=>broadStageFromLabel(label)==='offer')||'Offer';
      return flow[Math.min(flow.length-1,(n-1)%Math.max(1,flow.length-1))]||flow[0];
    }
    return initialStageLabel(candidate,positionFor(candidate),ownRecords,stored);
  };
  const broadStageOf=(candidate:Candidate)=>broadStageFromLabel(stageLabelOf(candidate)) as PipelineStage;

  const setStage=(candidate:Candidate,label:string,note:string,authority:'workflow'|'ai'|'manual'='manual',runId?:string)=>{
    const nextLabel=label.trim();const broad=broadStageFromLabel(nextLabel) as PipelineStage;
    const existing=pipeline[candidate.id];
    const accepted=!existing||canAuthorityOverride(existing as any,authority)||(existing.stageLabel||'')===nextLabel;
    if(!accepted)return false;
    const fromLabel=(existing?.stageLabel||stageLabelOf(candidate)).trim();
    const fromState:PipelineState=existing?{...existing}:{stage:broadStageFromLabel(fromLabel) as PipelineStage,stageLabel:fromLabel,updatedAt:new Date().toISOString(),note:'进入面试流程前状态',authority:'workflow'};
    const toState:PipelineState={...existing,stage:broad,stageLabel:nextLabel,updatedAt:new Date().toISOString(),note,authority,manualOverrideAt:authority==='manual'?new Date().toISOString():existing?.manualOverrideAt};
    if(fromLabel!==nextLabel){
      setPipelineHistory(prev=>[{id:`hist-${candidate.id}-${Date.now()}-${Math.random().toString(36).slice(2,6)}`,candidateId:candidate.id,candidateName:candidate.name,from:fromState,to:toState,action:note,authority,createdAt:new Date().toISOString()},...prev].slice(0,500));
      appendInterviewProcessLog({
        source: authority,
        status: 'success',
        action: authority==='manual'?'调整候选人流程':authority==='ai'?'AI推进候选人':'系统推进候选人',
        candidateId:candidate.id,
        candidateName:candidate.name,
        positionTitle:positionFor(candidate)?.title||candidate.position,
        fromStage:fromLabel,
        toStage:nextLabel,
        reason:note,
        detail:authority==='manual'?'由 HR / 业务人员主动操作，可撤回。':authority==='ai'?'AI 依据岗位流程和已开启规则执行。':'当前节点条件已满足，系统按岗位流程进入下一节点。',
        actor:authority==='manual'?'HR / 业务人员':authority==='ai'?'AI 招聘助手':'系统',
        runId
      });
    }
    setPipeline(prev=>{
      const current=prev[candidate.id];
      if(current&&!canAuthorityOverride(current as any,authority)&&(current.stageLabel||'')!==nextLabel)return prev;
      return {...prev,[candidate.id]:toState};
    });
    if(authority==='manual'){
      if(broad==='offer')onUpdateCandidate({...candidate,status:'offer',updateTime:new Date().toLocaleDateString()});
      else if(broad==='completed')onUpdateCandidate({...candidate,status:'onboarded',updateTime:new Date().toLocaleDateString()});
      else if(broad==='rejected')onUpdateCandidate({...candidate,status:'rejected',updateTime:new Date().toLocaleDateString()});
      else if(broad!=='screening')onUpdateCandidate({...candidate,status:'interview',updateTime:new Date().toLocaleDateString()});
    }
    return true;
  };

  const activeHistoryFor=(candidateId:string)=>pipelineHistory.find(item=>item.candidateId===candidateId&&!item.undoneAt);
  const withdrawCandidate=(candidate:Candidate)=>{
    const history=activeHistoryFor(candidate.id);
    if(!history){setToast(`${candidate.name} 暂无可撤回的推进记录`);return false;}
    const restore={...history.from,authority:'manual' as const,updatedAt:new Date().toISOString(),note:`HR撤回：${history.action}`,manualOverrideAt:new Date().toISOString()};
    setPipeline(prev=>({...prev,[candidate.id]:restore}));
    setPipelineHistory(prev=>prev.map(item=>item.id===history.id?{...item,undoneAt:new Date().toISOString()}:item));
    const latest=latestRecord(candidate.id,records);
    if(latest&&['candidate-confirming','scheduled','rescheduled'].includes(latest.status)&&stageLabelForRecord(latest,flowFor(candidate))===(history.to.stageLabel||'')){
      onUpdateRecord({...latest,status:'cancelled',result:'none'});
    }
    const broad=broadStageFromLabel(restore.stageLabel||'');
    const nextStatus:Candidate['status']=broad==='offer'?'offer':broad==='completed'?'onboarded':broad==='rejected'?'rejected':broad==='screening'?'resume_review':'interview';
    onUpdateCandidate({...candidate,status:nextStatus,updateTime:new Date().toLocaleDateString()});
    appendInterviewProcessLog({source:'manual',status:'success',action:'撤回候选人流程',candidateId:candidate.id,candidateName:candidate.name,positionTitle:positionFor(candidate)?.title||candidate.position,fromStage:history.to.stageLabel,toStage:restore.stageLabel,reason:`撤回最近一次推进：${history.action}`,detail:'已恢复上一流程阶段；若上一动作生成了尚未完成的面试邀约，相关邀约同步取消。',actor:'HR / 业务人员'});
    setToast(`已撤回 ${candidate.name}：${history.to.stageLabel||''} → ${restore.stageLabel||''}`);
    return true;
  };
  const createInvite=(candidate:Candidate,stageLabel:string,source:'manual'|'ai'|'workflow'='manual',runId?:string)=>{
    const stageType=stageTypeFromLabel(stageLabel);if(!stageType)return undefined;
    const round=stageType==='ai'?'AI面试':roundFromStageLabel(stageLabel);
    const activeInterview=records.find(r=>r.candidateId===candidate.id&&['candidate-confirming','scheduled','rescheduled','change-requested','feedback-pending'].includes(r.status));
    if(activeInterview){
      const sameRound=stageFromRecord(activeInterview)===stageType&&activeInterview.interviewRound===round;
      if(sameRound)return activeInterview;
      appendInterviewProcessLog({source,status:'warning',action:'阻止并行面试邀约',candidateId:candidate.id,candidateName:candidate.name,positionTitle:positionFor(candidate)?.title||candidate.position,fromStage:activeInterview.interviewRound,toStage:stageLabel,reason:`候选人当前仍有未完成的 ${activeInterview.interviewRound}，系统不允许同时发起下一轮面试。`,detail:'完成当前面试并确认结果后，系统会按岗位流程进入下一节点。',actor:source==='ai'?'AI 招聘助手':'系统',runId});
      setToast(`${candidate.name} 当前还有「${activeInterview.interviewRound}」未完成，请完成并确认结果后再进入下一轮`);
      return undefined;
    }
    const existing=records.find(r=>r.candidateId===candidate.id&&stageFromRecord(r)===stageType&&r.interviewRound===round&&['candidate-confirming','scheduled','rescheduled','feedback-pending'].includes(r.status));
    if(existing)return existing;
    const pos=positionFor(candidate);
    const config=stageConfigForRuntimeLabel(pos?.recruitingStages||getPositionFlow(pos),pos?.recruitingStageConfigs,stageLabel);
    const meetingMode=stageType==='ai'?'online':config.meetingMode||'online';
    const bookingMode=stageType==='ai'?'candidate-select':config.bookingMode||'candidate-select';
    const interviewerAssignment=stageType==='ai'?'auto-pool':config.interviewerAssignment||'auto-pool';
    const offlineAddress=meetingMode==='offline'?(config.offlineAddress||'').trim():'';
    const candidateNoticeText=(config.candidateNoticeChannels||['sms','email','system']).map(item=>item==='sms'?'短信':item==='email'?'邮件':'系统通知').join(' / ');
    const interviewerNoticeText=(config.interviewerNoticeChannels||['email','system']).map(item=>item==='sms'?'短信':item==='email'?'邮件':'系统通知').join(' / ');
    if(meetingMode==='offline'&&!offlineAddress){
      appendInterviewProcessLog({source,status:'waiting',action:'面试节点等待配置地址',candidateId:candidate.id,candidateName:candidate.name,positionTitle:pos?.title||candidate.position,fromStage:stageLabel,toStage:stageLabel,reason:`${stageLabel} 已配置为线下面试，但岗位流程中尚未填写线下面试地址。`,detail:'AI不会向候选人发送不完整的线下邀请。请先在岗位招聘流程中补充地址。',actor:source==='ai'?'AI 招聘助手':'系统'});
      setToast(`${candidate.name}：${stageLabel} 为线下面试，请先在岗位流程配置地址`);return undefined;
    }
    if(stageType!=='ai'&&(bookingMode==='hr-schedule'||interviewerAssignment==='manual')){
      appendInterviewProcessLog({source,status:'waiting',action:'等待人工排期',candidateId:candidate.id,candidateName:candidate.name,positionTitle:pos?.title||candidate.position,fromStage:stageLabel,toStage:stageLabel,reason:`${stageLabel} 的岗位规则需要人工排期或指定面试官。`,detail:`AI已进入该面试节点，但不会越过人工面试官选择。请在面试日历选择面试官和时间；保存并通知后，候选人会收到${meetingMode==='offline'?`时间和地址（${offlineAddress}）`:'时间和在线视频入口'}。默认通知：候选人 ${candidateNoticeText}；面试官 ${interviewerNoticeText||'不通知'}。`,actor:source==='ai'?'AI 招聘助手':source==='workflow'?'系统':'HR / 业务人员',runId});
      setToast(`${candidate.name} 已进入 ${stageLabel}，当前规则需要人工排期/指定面试官，请从面试日历安排`);return undefined;
    }
    const role=stageType==='business'?'业务面试官':stageType==='ai'?'AI面试官':'HR';
    const who=stageType==='ai'?'世纪云猎 AI 面试官':interviewerAssignment==='manual'?'待 HR 指定面试官':'待候选人选时后按空闲自动分配';
    const id=`record-flow-${candidate.id}-${Date.now()}-${Math.random().toString(36).slice(2,6)}`;
    const token=`flow-${candidate.id}-${Date.now()}`;
    const link=`#/candidate-interview?token=${token}&candidateId=${encodeURIComponent(candidate.id)}&positionId=${encodeURIComponent(pos?.id||'')}&interviewType=${stageType}&round=${encodeURIComponent(round)}`;
    const rec:InterviewRecord={id,candidateId:candidate.id,candidateName:candidate.name,source:candidate.channel,positionTitle:pos?.title||candidate.position,interviewRound:round,interviewer:who,interviewerRole:role,interviewTime:'待候选人选择',durationMinutes:stageType==='business'?60:45,status:'candidate-confirming',result:'none',aiSummaryStatus:'pending',interviewStageType:stageType,meetingMode,offlineAddress:offlineAddress||undefined,bookingMode,interviewerAssignment,feedbackRequired:false,candidateInviteLink:link};
    onUpdateRecord(rec);
    const modeText=meetingMode==='offline'?`线下面试，候选人确认时间后通知地址：${offlineAddress}`:'在线视频，候选人确认时间后生成在线面试入口';
    appendInterviewProcessLog({source,status:'success',action:'生成面试邀约',candidateId:candidate.id,candidateName:candidate.name,positionTitle:pos?.title||candidate.position,fromStage:stageLabel,toStage:stageLabel,reason:source==='ai'?'该岗位当前节点为面试节点，且 AI 自动邀约规则已开启。':source==='workflow'?'上一节点已完成，岗位流程自动进入面试节点。':'HR / 业务人员主动发起当前面试。',detail:`已生成 ${stageLabel} 候选人专属选时链接。${modeText}；面试官规则：${interviewerAssignment==='manual'?'HR指定':'按可用面试官自动分配'}；默认通知：候选人 ${candidateNoticeText}${stageType==='ai'?'':`，面试官 ${interviewerNoticeText||'不通知'}`}。`,actor:source==='ai'?'AI 招聘助手':source==='workflow'?'系统':'HR / 业务人员',runId});
    return rec;
  };

  // 工作流自动推进：岗位流程是唯一顺序来源。人工评价确认完成后，系统进入该岗位配置的下一节点。
  useEffect(()=>{
    const advances:Array<{candidate:Candidate;from:string;to:string;record:InterviewRecord}>=[];
    const rejects:Array<{candidate:Candidate;from:string;record:InterviewRecord}>=[];
    candidates.forEach(candidate=>{
      const pos=positionFor(candidate);const flow=getPositionFlow(pos);const current=stageLabelOf(candidate);
      if(['已完成','已淘汰'].includes(current))return;
      const completed=[...records].filter(r=>r.candidateId===candidate.id&&recordHasFinalHumanDecision(r,evaluations)).sort((a,b)=>(b.feedbackConfirmedAt||b.interviewTime||'').localeCompare(a.feedbackConfirmedAt||a.interviewTime||''));
      const matched=completed.find(r=>stageLabelForRecord(r,flow)===current);
      if(!matched)return;
      if(matched.result==='rejected'){rejects.push({candidate,from:current,record:matched});return;}
      if(matched.result==='passed'){
        const next=nextCandidateFlowStageLabel(current,candidate,pos);
        if(next!==current)advances.push({candidate,from:current,to:next,record:matched});
      }
    });
    if(!advances.length&&!rejects.length)return;
    setPipeline(prev=>{
      let changed=false;const next={...prev};
      rejects.forEach(({candidate,from})=>{const current=next[candidate.id];if(current?.authority==='manual'&&(current.stageLabel||'')!==from)return;next[candidate.id]={...current,stage:'rejected',stageLabel:'已淘汰',updatedAt:new Date().toISOString(),note:`${from}人工评价不通过，系统停止推进`,authority:'workflow'};changed=true;});
      advances.forEach(({candidate,from,to})=>{const current=next[candidate.id];if(current?.authority==='manual'&&(current.stageLabel||'')!==from)return;next[candidate.id]={...current,stage:broadStageFromLabel(to) as PipelineStage,stageLabel:to,updatedAt:new Date().toISOString(),note:`${from}评价已确认 · 系统进入 ${to}`,authority:'workflow',manualOverrideAt:current?.manualOverrideAt};changed=true;});
      return changed?next:prev;
    });
    if(advances.length||rejects.length){
      const entries:PipelineHistoryEntry[]=[];
      rejects.forEach(({candidate,from})=>{
        const current=pipeline[candidate.id]||{stage:broadStageFromLabel(from) as PipelineStage,stageLabel:from,updatedAt:new Date().toISOString(),authority:'workflow' as const};
        entries.push({id:`hist-auto-${candidate.id}-${Date.now()}-${Math.random().toString(36).slice(2,6)}`,candidateId:candidate.id,candidateName:candidate.name,from:{...current,stageLabel:from,stage:broadStageFromLabel(from) as PipelineStage},to:{...current,stage:'rejected',stageLabel:'已淘汰',updatedAt:new Date().toISOString(),note:`${from}人工评价不通过，系统停止推进`,authority:'workflow'},action:`${from}评价不通过 → 已淘汰`,authority:'workflow',createdAt:new Date().toISOString()});
      });
      advances.forEach(({candidate,from,to})=>{
        const current=pipeline[candidate.id]||{stage:broadStageFromLabel(from) as PipelineStage,stageLabel:from,updatedAt:new Date().toISOString(),authority:'workflow' as const};
        entries.push({id:`hist-auto-${candidate.id}-${Date.now()}-${Math.random().toString(36).slice(2,6)}`,candidateId:candidate.id,candidateName:candidate.name,from:{...current,stageLabel:from,stage:broadStageFromLabel(from) as PipelineStage},to:{...current,stage:broadStageFromLabel(to) as PipelineStage,stageLabel:to,updatedAt:new Date().toISOString(),note:`${from}评价已确认 · 系统进入 ${to}`,authority:'workflow'},action:`${from}完成 → ${to}`,authority:'workflow',createdAt:new Date().toISOString()});
      });
      setPipelineHistory(prev=>[...entries,...prev].slice(0,500));
      rejects.forEach(({candidate,from})=>appendInterviewProcessLog({source:'workflow',status:'success',action:'人工评价不通过，自动停止流程',candidateId:candidate.id,candidateName:candidate.name,positionTitle:positionFor(candidate)?.title||candidate.position,fromStage:from,toStage:'已淘汰',reason:`${from} 已提交人工不通过结论。`,detail:'系统停止后续推进并保留本轮评价结果。',actor:'系统'}));
      advances.forEach(({candidate,from,to})=>appendInterviewProcessLog({source:'workflow',status:'success',action:'评价完成后自动推进',candidateId:candidate.id,candidateName:candidate.name,positionTitle:positionFor(candidate)?.title||candidate.position,fromStage:from,toStage:to,reason:`${from} 的人工评价已确认通过，岗位设置的下一节点为 ${to}。`,detail:`系统已自动进入 ${to}${stageTypeFromLabel(to)?'，并准备对应面试邀约':''}。`,actor:'系统'}));
    }
    advances.forEach(({candidate,to})=>{
      const broad=broadStageFromLabel(to);
      if(stageTypeFromLabel(to))createInvite(candidate,to,'workflow');
    });
    if(advances.length)setToast(`${advances.length} 位候选人已依据岗位流程自动进入下一阶段`);
  // eslint-disable-next-line react-hooks/exhaustive-deps
  },[records,evaluations,positions,candidates]);

  const allRows=useMemo(()=>candidates.map(candidate=>({candidate,stageLabel:stageLabelOf(candidate),stage:broadStageOf(candidate),record:latestRecord(candidate.id,records)})),[candidates,records,pipeline,positions]);
  const stageCounts=useMemo(()=>allRows.reduce((acc,row)=>{acc[row.stage]=(acc[row.stage]||0)+1;return acc;},{} as Record<string,number>),[allRows]);
  const rowTimeValue=(row:{candidate:Candidate;record?:InterviewRecord})=>{
    const raw=row.record?.interviewTime||pipeline[row.candidate.id]?.updatedAt||row.candidate.updateTime||'';
    const timestamp=new Date(raw.includes(' ')&&!raw.includes('T')?raw.replace(' ','T'):raw).getTime();
    return Number.isFinite(timestamp)?timestamp:0;
  };
  const candidateRows=useMemo(()=>allRows.filter(row=>(stageFilter==='all'||row.stage===stageFilter)&&(positionFilter==='all'||row.candidate.position===positionFilter)&&(!keyword.trim()||`${row.candidate.name} ${row.candidate.position} ${row.candidate.phone}`.toLowerCase().includes(keyword.trim().toLowerCase()))).sort((a,b)=>{const ap=pinnedCandidates.includes(a.candidate.id)?0:1;const bp=pinnedCandidates.includes(b.candidate.id)?0:1;if(ap!==bp)return ap-bp;const timeDiff=rowTimeValue(b)-rowTimeValue(a);if(timeDiff!==0)return timeDiff;return (b.candidate.updateTime||'').localeCompare(a.candidate.updateTime||'');}),[allRows,stageFilter,positionFilter,keyword,pinnedCandidates,pipeline]);
  const pages=Math.max(1,Math.ceil(candidateRows.length/pageSize));const shown=candidateRows.slice((Math.min(page,pages)-1)*pageSize,Math.min(page,pages)*pageSize);
  useEffect(()=>{setPage(1);setSelected(new Set());},[stageFilter,positionFilter,keyword]);
  const unreadReminderCount=reminders.filter(item=>!readReminderIds.includes(item.id)).length;
  const effectiveReminderCount=reminders.length?unreadReminderCount:reminderCount;
  const markReminderRead=(id:string)=>setReadReminderIds(prev=>prev.includes(id)?prev:[...prev,id]);
  const markAllRemindersRead=()=>setReadReminderIds(Array.from(new Set([...readReminderIds,...reminders.map(item=>item.id)])));
  const reminderNotifications=useMemo<NotificationItem[]>(()=>reminders.map(item=>({
    id:item.id,
    type:item.category==='interview'?'interview_reminder':'workflow_todo',
    title:item.title,
    description:`${item.candidateName} · ${item.stageLabel} · ${item.todo}`,
    time:item.statusText,
    isRead:readReminderIds.includes(item.id),
    payload:{
      candidateId:item.candidateId,
      reminderId:item.id,
      priority:item.priority,
      category:item.category,
      route:item.route,
      actionLabel:'定位',
      detailRows:[
        {label:'候选人',value:item.candidateName},
        {label:'岗位',value:item.positionTitle},
        {label:'当前流程',value:item.stageLabel},
        {label:'提醒对象',value:item.remindTarget},
        ...(item.interviewTime?[{label:'面试时间',value:item.interviewTime}]:[]),
        {label:'提醒原因',value:item.reason}
      ]
    }
  })),[reminders,readReminderIds]);
  const locateReminderCandidate=(notif:NotificationItem)=>{
    const candidateId=String(notif.payload?.candidateId||'');
    if(!candidateId)return;
    markReminderRead(notif.id);
    setReminderCenterOpen(false);
    setKeyword('');setStageFilter('all');setPositionFilter('all');setPage(1);setFocusedCandidateId(candidateId);
    window.setTimeout(()=>document.getElementById(`interview-row-${candidateId}`)?.scrollIntoView({behavior:'smooth',block:'center'}),120);
    window.setTimeout(()=>setFocusedCandidateId(''),2600);
  };
  const evaluationSummary=(record?:InterviewRecord)=>{if(!record)return '—';const evaluation=evaluationFor(record,evaluations);const raw=(evaluation?.humanEvaluation||evaluation?.processNotes||evaluation?.aiEvaluation||'').trim();if(!raw)return record.status==='feedback-pending'?'等待面试官确认本轮结果。':'本轮暂无补充评价。';const sentences=raw.split(/(?<=[。！？!?])/).filter(Boolean).slice(0,2).join('');return sentences.length>76?`${sentences.slice(0,76)}…`:sentences;};

  const selectedCandidates=()=>candidates.filter(c=>selected.has(c.id));
  const batchWithdraw=()=>{const ids=selectedCandidates().filter(candidate=>activeHistoryFor(candidate.id)).map(candidate=>candidate.id);if(!ids.length){setToast('所选候选人暂无可撤回的推进记录');return;}setWithdrawConfirm({candidateIds:ids,label:`批量撤回 ${ids.length} 位候选人的最近一次推进`});};
  const batchInvite=()=>{let invited=0,waiting=0,skipped=0;selectedCandidates().forEach(candidate=>{const current=stageLabelOf(candidate);const pos=positionFor(candidate);const target=stageTypeFromLabel(current)?current:nextCandidateFlowStageLabel(current,candidate,pos);if(!stageTypeFromLabel(target)){skipped++;return;}const active=records.find(record=>record.candidateId===candidate.id&&['candidate-confirming','scheduled','rescheduled','change-requested','feedback-pending'].includes(record.status));if(active){skipped++;return;}if(target!==current&&!setStage(candidate,target,'HR批量发起面试邀约','manual')){skipped++;return;}const created=createInvite(candidate,target,'manual');if(created)invited++;else waiting++;});const parts=[invited?`${invited} 位已生成独立邀约`:'',waiting?`${waiting} 位进入人工排期`:'',skipped?`${skipped} 位因当前节点/进行中面试被跳过`:''].filter(Boolean);setToast(parts.length?parts.join('，'):'当前没有可发起邀约的候选人');};
  const batchRemind=()=>{let count=0;selectedCandidates().forEach(c=>{const r=latestRecord(c.id,records);if(r){onUpdateRecord({...r,feedbackReminderCount:(r.feedbackReminderCount||0)+1,feedbackReminderLastAt:new Date().toISOString()});const targets=r.status==='feedback-pending'?`面试官 ${r.interviewer}`:r.status==='candidate-confirming'?`候选人 ${c.name}`:`候选人 ${c.name} + 面试官 ${r.interviewer||'当前面试官'}`;appendInterviewProcessLog({source:'manual',status:'success',action:'发送流程提醒',candidateId:c.id,candidateName:c.name,positionTitle:positionFor(c)?.title||c.position,fromStage:stageLabelOf(c),toStage:stageLabelOf(c),reason:'HR 批量发送提醒。',detail:`提醒对象：${targets}；当前状态：${STATUS_LABEL_MAP[r.status]}。`,actor:'HR / 业务人员'});count++;}});setToast(count?`已对 ${count} 位候选人的当前待办发送对应提醒`:'所选候选人当前没有可提醒任务');};
  const batchAdvance=()=>{let count=0,skipped=0;selectedCandidates().forEach(candidate=>{const current=stageLabelOf(candidate);if(['已完成','已淘汰'].includes(current)){skipped++;return;}const active=records.find(record=>record.candidateId===candidate.id&&['candidate-confirming','scheduled','rescheduled','change-requested','feedback-pending'].includes(record.status));if(active){skipped++;return;}const next=nextCandidateFlowStageLabel(current,candidate,positionFor(candidate));if(next===current){skipped++;return;}if(!setStage(candidate,next,`HR手动批量推进：${current} → ${next}`,'manual')){skipped++;return;}if(stageTypeFromLabel(next))createInvite(candidate,next,'manual');count++;});setToast(`已手动推进 ${count} 人${skipped?`，${skipped} 位因流程已结束或仍有进行中面试被跳过`:''}`);};
  const batchOffer=()=>{const list=selectedCandidates();let count=0;list.forEach(candidate=>{const flow=flowFor(candidate);const offer=flow.find(label=>broadStageFromLabel(label)==='offer')||'Offer';const current=stageLabelOf(candidate);const biz=latestRecordOf(candidate.id,records,'business');if(broadStageFromLabel(current)==='offer'||(biz?.status==='completed'&&biz.result==='passed')){setStage(candidate,offer,'HR批量发送 Offer','manual');setPipeline(prev=>({...prev,[candidate.id]:{...prev[candidate.id],stage:'offer',stageLabel:offer,updatedAt:new Date().toISOString(),offerSent:true,note:'HR已发送 Offer',authority:'manual',manualOverrideAt:new Date().toISOString()}}));appendInterviewProcessLog({source:'manual',status:'success',action:'发送 Offer',candidateId:candidate.id,candidateName:candidate.name,positionTitle:positionFor(candidate)?.title||candidate.position,fromStage:current,toStage:offer,reason:'HR 批量确认满足 Offer 条件并执行发送。',detail:'已记录 Offer 发送状态。',actor:'HR / 业务人员'});count++;}});setToast(count?`已发送 ${count} 份独立 Offer`:'没有满足 Offer 条件的候选人');};
  const batchReject=()=>{const list=selectedCandidates();list.forEach(c=>{if(broadStageFromLabel(stageLabelOf(c))==='screening')collectResumeReject(c,'hr-resume-reject','HR批量简历筛选不通过');setStage(c,'已淘汰','HR批量标记不通过','manual');});setToast(`已人工终止 ${list.length} 位候选人的流程`);};
  const selectableRows=viewMode==='list'?candidateRows:shown;
  const toggleAll=()=>{const ids=selectableRows.map(r=>r.candidate.id);const all=ids.every(id=>selected.has(id));setSelected(prev=>{const next=new Set(prev);ids.forEach(id=>all?next.delete(id):next.add(id));return next;});};
  const currentAll=selectableRows.length>0&&selectableRows.every(r=>selected.has(r.candidate.id));
  const filteredAll=candidateRows.length>0&&candidateRows.every(r=>selected.has(r.candidate.id));
  const toggleFilteredAll=()=>setSelected(prev=>{const next=new Set(prev);candidateRows.forEach(row=>filteredAll?next.delete(row.candidate.id):next.add(row.candidate.id));return next;});
  const executeWithdraw=()=>{if(!withdrawConfirm)return;let count=0;withdrawConfirm.candidateIds.forEach(id=>{const candidate=candidates.find(item=>item.id===id);if(candidate&&withdrawCandidate(candidate))count++;});setWithdrawConfirm(null);if(count)setToast(`已撤回 ${count} 位候选人的最近一次推进`);};
  const positionEntries=(candidate:Candidate)=>{const relations=[...(candidate.positionRelations||[])];if(!relations.some(item=>item.positionTitle===candidate.position)){const pos=positions.find(item=>item.title===candidate.position);relations.unshift({positionId:pos?.id||`current-${candidate.id}`,positionTitle:candidate.position,department:pos?.department||'—',location:pos?.location||'—',aiScore:candidate.aiResumeScore||candidate.matchScore,matchRate:candidate.matchScore,stageStatus:'当前岗位',owner:'招聘HR',updatedTime:candidate.updateTime});}return relations.sort((a,b)=>(b.updatedTime||'').localeCompare(a.updatedTime||''));};
  const updateCurrentPosition=(candidate:Candidate,title:string)=>{const pos=positions.find(item=>item.title===title);refreshCandidateFlowSnapshot({...candidate,position:title},pos);const relation={positionId:pos?.id||`position-${Date.now()}`,positionTitle:title,department:pos?.department||'',location:pos?.location||'',aiScore:candidate.aiResumeScore||candidate.matchScore,matchRate:candidate.matchScore,stageStatus:'当前岗位',owner:'招聘HR',updatedTime:new Date().toLocaleString('zh-CN',{hour12:false})};onUpdateCandidate({...candidate,position:title,positionRelations:[relation,...(candidate.positionRelations||[]).filter(item=>item.positionTitle!==title)],updateTime:new Date().toLocaleString('zh-CN',{hour12:false})});setPositionHistoryCandidate(prev=>prev?{...prev,position:title,positionRelations:[relation,...(prev.positionRelations||[]).filter(item=>item.positionTitle!==title)]}:prev);appendInterviewProcessLog({source:'manual',status:'success',action:'调整候选人当前岗位',candidateId:candidate.id,candidateName:candidate.name,positionTitle:title,fromStage:stageLabelOf(candidate),toStage:stageLabelOf(candidate),reason:'HR在岗位记录中调整当前岗位。',detail:'历史岗位记录继续保留，后续流程读取新的当前岗位招聘流程。',actor:'HR'});};

  const responsibleNameFor=(candidate:Candidate,stageLabel:string,record?:InterviewRecord)=>{
    const broad=broadStageFromLabel(stageLabel);
    const recordStage=record ? stageFromRecord(record) : undefined;
    if(record?.interviewer && record.interviewer !== 'AI 面试官' && recordStage && stageTypeFromLabel(stageLabel)===recordStage) return record.interviewer;
    if(stageTypeFromLabel(stageLabel)==='ai'||broad==='ai_interview') return '世纪云猎 AI';
    if(broad==='business_review'||broad==='business_round2'||stageTypeFromLabel(stageLabel)==='business'){
      const text=`${candidate.position} ${positionFor(candidate)?.department||''}`;
      if(/产品/.test(text)) return '样例02';
      if(/后端|Java|Go|研发|技术|前端|算法|AI/.test(text)) return /后端|Java|Go/.test(text)?'样例01':'演示成员08';
      return '演示成员02';
    }
    if(broad==='completed'||broad==='rejected') return '—';
    const seed=Array.from(candidate.id).reduce((sum,char)=>sum+char.charCodeAt(0),0);
    return seed%2===0?'演示成员05':'演示成员06';
  };

  const collectResumeReject=(candidate:Candidate,sourceKind:'hr-resume-reject'|'business-resume-reject',reason:string)=>{
    const signals=inferResumeRejectionSignals(candidate,reason);
    collectInterviewBadCase({id:`resume-bad-${candidate.id}-${Date.now()}`,eventId:`resume-screen-${candidate.id}-${Date.now()}`,candidateId:candidate.id,candidateName:candidate.name,positionTitle:positionFor(candidate)?.title||candidate.position,interviewRound:sourceKind==='business-resume-reject'?'业务简历筛选':'HR简历筛选',interviewerRole:sourceKind==='business-resume-reject'?'业务部门':'HR',interviewerName:sourceKind==='business-resume-reject'?'岗位所属业务负责人':'招聘HR',humanEvaluation:reason,aiEvaluation:candidate.aiSummary||'AI简历评价作为辅助证据',createdAt:new Date().toISOString(),promptTarget:'resume-screening',sourceKind,...signals});
  };

  const changeStageInOrder=(candidate:Candidate,targetLabel:string)=>{
    const currentLabel=stageLabelOf(candidate);
    if(targetLabel===currentLabel)return;
    const flow=flowFor(candidate);
    const currentIndex=flow.indexOf(currentLabel);
    const targetIndex=flow.indexOf(targetLabel);
    const active=records.find(record=>record.candidateId===candidate.id&&['candidate-confirming','scheduled','rescheduled','change-requested','feedback-pending'].includes(record.status));
    if(active&&targetIndex>currentIndex){
      setToast(`${candidate.name} 当前「${active.interviewRound}」尚未完成，不能提前进入下一流程`);
      return;
    }
    if(currentIndex>=0&&targetIndex>currentIndex+1){
      setToast(`流程需按顺序推进：请先完成「${flow[currentIndex+1]}」`);
      return;
    }
    setStage(candidate,targetLabel,'HR手动调整流程阶段','manual');
  };

  const currentStageAction=(candidate:Candidate,stageLabel:string)=>{
    const broad=broadStageFromLabel(stageLabel);const record=latestRecord(candidate.id,records);
    if(broad==='offer'){setPipeline(prev=>({...prev,[candidate.id]:{...prev[candidate.id],stage:'offer',stageLabel,updatedAt:new Date().toISOString(),offerSent:true,note:'HR已手动发送 Offer',authority:'manual',manualOverrideAt:new Date().toISOString()}}));appendInterviewProcessLog({source:'manual',status:'success',action:'发送 Offer',candidateId:candidate.id,candidateName:candidate.name,positionTitle:positionFor(candidate)?.title||candidate.position,fromStage:stageLabel,toStage:stageLabel,reason:'HR 在候选人当前 Offer 节点主动发送。',detail:'已记录 Offer 发送状态。',actor:'HR / 业务人员'});setToast(`已向 ${candidate.name} 发送 Offer`);return;}
    if(record?.status==='feedback-pending'){appendInterviewProcessLog({source:'manual',status:'success',action:'系统提醒提交面试评价',candidateId:candidate.id,candidateName:candidate.name,positionTitle:positionFor(candidate)?.title||candidate.position,fromStage:stageLabel,toStage:stageLabel,reason:'当前面试已结束，等待面试官评价。',detail:`已通过系统通知提醒 ${record.interviewer} 提交评价。`,actor:'HR / 业务人员'});setToast(`已提醒 ${record.interviewer} 提交 ${candidate.name} 的面试评价`);return;}
    if(record?.status==='candidate-confirming'){appendInterviewProcessLog({source:'manual',status:'success',action:'提醒候选人完成选时',candidateId:candidate.id,candidateName:candidate.name,positionTitle:positionFor(candidate)?.title||candidate.position,fromStage:stageLabel,toStage:stageLabel,reason:'候选人尚未确认面试时间。',detail:'沿用首次邀约设置的通知方式再次提醒候选人。',actor:'HR / 业务人员'});setToast(`已沿用原通知方式提醒 ${candidate.name} 完成选时`);return;}
    if(record&&['scheduled','rescheduled'].includes(record.status)){appendInterviewProcessLog({source:'manual',status:'success',action:'发送面试提醒',candidateId:candidate.id,candidateName:candidate.name,positionTitle:positionFor(candidate)?.title||candidate.position,fromStage:stageLabel,toStage:stageLabel,reason:'面试已预约，需要提醒参会。',detail:`已同时提醒候选人 ${candidate.name} 与面试官 ${record.interviewer||'当前面试官'}。`,actor:'HR / 业务人员'});setToast(`已同时提醒 ${candidate.name} 与 ${record.interviewer||'当前面试官'} 参加面试`);return;}
    let target=stageTypeFromLabel(stageLabel)?stageLabel:nextCandidateFlowStageLabel(stageLabel,candidate,positionFor(candidate));
    if(stageTypeFromLabel(target)){
      const active=records.find(item=>item.candidateId===candidate.id&&['candidate-confirming','scheduled','rescheduled','change-requested','feedback-pending'].includes(item.status));
      if(active){setToast(`${candidate.name} 当前还有「${active.interviewRound}」未完成，请先处理本轮面试`);return;}
      const created=createInvite(candidate,target,'manual');
      if(created){if(target!==stageLabel)setStage(candidate,target,`HR手动推进到 ${target}`,'manual');setToast(`已为 ${candidate.name} 发起 ${target} 邀约`);return;}
      setToast(`${candidate.name} 的 ${target} 需要先完成岗位面试配置或人工排期，请从面试日历继续处理`);return;
    }
    setToast('当前节点按岗位流程推进；如需调整可修改流程阶段。');
  };


  useEffect(()=>{
    const quick=(event:Event)=>{
      const detail=(event as CustomEvent<{candidateId?:string;action?:string}>).detail||{};
      const candidate=candidates.find(item=>item.id===detail.candidateId);
      if(!candidate||!detail.action)return;
      setKeyword('');setStageFilter('all');setPositionFilter('all');setPage(1);
      const stageLabel=stageLabelOf(candidate);
      if(detail.action==='resume-pass'){
        const next=nextCandidateFlowStageLabel(stageLabel,candidate,positionFor(candidate));
        if(next!==stageLabel){
          const ok=setStage(candidate,next,'从待办弹窗确认简历通过','manual');
          if(ok&&stageTypeFromLabel(next))createInvite(candidate,next,'manual');
          setToast(ok?`${candidate.name} 已通过简历筛选并进入 ${next}`:'当前流程已被人工更新，请刷新后重试');
        }else setToast('当前岗位没有可继续推进的下一节点');
      }else if(detail.action==='resume-reject'){
        collectResumeReject(candidate,'hr-resume-reject','HR通过待办确认该候选人简历不通过');
        setStage(candidate,'已淘汰','从待办弹窗确认简历不通过','manual');
        setToast(`${candidate.name} 已标记为不通过`);
      }else if(['remind-candidate','remind-evaluator','offer'].includes(detail.action)){
        currentStageAction(candidate,stageLabel);
      }
      window.setTimeout(()=>document.getElementById(`interview-row-${candidate.id}`)?.scrollIntoView({behavior:'smooth',block:'center'}),80);
    };
    window.addEventListener('s-ai-interview:reminder-quick-action',quick);
    return()=>window.removeEventListener('s-ai-interview:reminder-quick-action',quick);
  },[candidates,positions,records,pipeline,evaluations]);

  return <div className="interview-records-readable space-y-4 pb-10 text-sm text-slate-700">
    <section className="rounded-3xl bg-white p-4 shadow-sm ring-1 ring-slate-200/80">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <div><h2 className="text-base font-black text-slate-950">面试流程</h2><p className="mt-0.5 text-xs text-slate-400">由招聘团队统一邀约、排期、协作与推进</p></div>
        </div>
        <div className="flex items-center gap-2">
          <button onClick={()=>setReminderCenterOpen(true)} className="relative inline-flex h-10 items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 text-sm font-black text-slate-700 hover:border-blue-200 hover:bg-blue-50 hover:text-blue-700" title="提醒" aria-label="提醒"><BellRing className="h-4 w-4"/>提醒{effectiveReminderCount>0&&<span className="ml-1 min-w-5 rounded-full bg-rose-500 px-1 text-center text-[10px] font-black leading-5 text-white">{effectiveReminderCount>99?'99+':effectiveReminderCount}</span>}</button>
          <div className="flex h-10 items-center gap-1 rounded-xl bg-slate-50 p-1 ring-1 ring-slate-200/70">
            <button onClick={()=>setViewMode('list')} className={`inline-flex h-8 items-center gap-1.5 rounded-lg px-3 text-sm font-bold transition ${viewMode==='list'?'bg-white text-slate-950 shadow-sm':'text-slate-500'}`}><LayoutList className="h-4 w-4"/>列表</button>
            <button onClick={()=>setViewMode('flow')} className={`inline-flex h-8 items-center gap-1.5 rounded-lg px-3 text-sm font-bold transition ${viewMode==='flow'?'bg-white text-blue-700 shadow-sm':'text-slate-500'}`}><Milestone className="h-4 w-4"/>流程图</button>
          </div>
        </div>
      </div>

      <div className="mt-4 grid gap-2 lg:grid-cols-[minmax(260px,1fr)_220px]">
        <label className="flex h-10 min-w-0 items-center gap-2 rounded-xl border border-slate-200 bg-white px-3 focus-within:border-blue-400"><Search className="h-4 w-4 text-slate-400"/><input value={keyword} onChange={e=>setKeyword(e.target.value)} placeholder="姓名 / 岗位 / 手机" className="min-w-0 flex-1 text-sm outline-none"/></label>
        <select value={positionFilter} onChange={e=>setPositionFilter(e.target.value)} className="h-10 w-full rounded-xl border border-slate-200 bg-white px-3 text-sm font-bold text-slate-700"><option value="all">全部岗位</option>{positions.map(p=><option key={p.id} value={p.title}>{p.title}</option>)}</select>
      </div>
      <div className="mt-3 flex flex-wrap items-center gap-2">
        <span className="inline-flex h-8 items-center gap-1.5 text-xs font-black text-slate-500"><Workflow className="h-4 w-4 text-blue-600"/>流程筛选</span>
        <div className="flex flex-wrap gap-1.5">
          {FLOW_FILTER_OPTIONS.map(item=>{const count=item.value==='all'?allRows.length:(stageCounts[item.value]||0);const active=stageFilter===item.value;return <button key={item.value} type="button" onClick={()=>setStageFilter(item.value)} className={`inline-flex h-8 items-center gap-1.5 rounded-lg border px-2.5 text-xs font-black transition ${active?'border-blue-600 bg-blue-600 text-white shadow-sm':'border-slate-200 bg-white text-slate-600 hover:border-blue-200 hover:bg-blue-50 hover:text-blue-700'}`}>{item.label}<span className={`rounded-full px-1.5 py-0.5 text-[10px] ${active?'bg-white/20 text-white':'bg-slate-100 text-slate-400'}`}>{count}</span></button>;})}
        </div>
      </div>
      <div className="mt-3 flex flex-wrap items-center gap-2 border-t border-slate-100 pt-3">
        <button onClick={toggleAll} className="h-9 rounded-xl border border-slate-200 bg-white px-3 text-xs font-black text-slate-600 hover:border-blue-200 hover:text-blue-700">{currentAll?'取消当前页':'选择当前页'}</button>
        <button onClick={toggleFilteredAll} className="h-9 rounded-xl border border-blue-100 bg-blue-50 px-3 text-xs font-black text-blue-700">{filteredAll?'取消全选':'全选结果'} {candidateRows.length}</button>
        <span className="ml-auto text-xs font-bold text-slate-400">特别关注优先 · 按时间排序</span>
      </div>
    </section>

    {selected.size>0&&<section className="sticky top-2 z-30 flex flex-wrap items-center gap-2 rounded-2xl border border-blue-100 bg-white px-5 py-3.5 text-slate-700 shadow-xl"><span className="mr-2 text-sm font-black text-blue-700">已选择 {selected.size} 人</span><button onClick={batchInvite} className="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 px-3 py-2 text-xs font-bold text-white hover:bg-blue-700"><Send className="h-3.5 w-3.5"/>批量邀约</button><button onClick={()=>openBusinessGrant(Array.from(selected))} className="inline-flex items-center gap-1.5 rounded-lg border border-cyan-200 bg-cyan-50 px-3 py-2 text-xs font-bold text-cyan-700"><BriefcaseBusiness className="h-3.5 w-3.5"/>指定业务人员</button><button onClick={batchRemind} className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-700"><BellRing className="h-3.5 w-3.5"/>批量提醒</button><button onClick={batchAdvance} className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-700"><Zap className="h-3.5 w-3.5"/>批量推进</button><button onClick={batchWithdraw} className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-700"><Undo2 className="h-3.5 w-3.5"/>撤回</button><button onClick={batchOffer} className="rounded-lg bg-blue-600 px-3 py-2 text-xs font-bold text-white">发 Offer</button><button onClick={batchReject} className="rounded-lg bg-rose-50 px-3 py-2 text-xs font-bold text-rose-700 ring-1 ring-rose-100">批量淘汰</button><button onClick={()=>setSelected(new Set())} className="ml-auto rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-600">取消</button></section>}

    {viewMode==='list' ? (
      <section id="interview-candidate-section" className="scroll-mt-20 overflow-hidden rounded-3xl bg-white shadow-sm ring-1 ring-slate-200/80">
        <div className="border-b border-slate-100 bg-white px-5 py-3"><div className="flex flex-wrap items-center justify-between gap-2"><p className="text-sm font-black text-slate-900">候选人</p><span className="rounded-full bg-slate-50 px-2.5 py-1 text-[10px] font-bold text-slate-500 ring-1 ring-slate-200">{candidateRows.length} 人</span></div></div>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[1320px] table-fixed text-center text-sm">
            <colgroup><col className="w-12"/><col className="w-[155px]"/><col className="w-[175px]"/><col className="w-[165px]"/><col className="w-[125px]"/><col className="w-[90px]"/><col className="w-[160px]"/><col className="w-[420px]"/></colgroup>
            <thead className="border-b border-slate-100 bg-slate-50/80 text-xs font-black text-slate-500"><tr><th className="px-3 py-4 text-center"><input type="checkbox" checked={currentAll} onChange={toggleAll}/></th><th className="px-3 py-4 text-center">候选人</th><th className="px-3 py-4 text-center">岗位</th><th className="px-3 py-4 text-center">当前流程</th><th className="px-3 py-4 text-center">面试状态</th><th className="px-2 py-4 text-center">评分</th><th className="px-3 py-4 text-left">评价</th><th className="px-3 py-4 text-center">操作</th></tr></thead>
            <tbody className="divide-y divide-slate-100">{candidateRows.map(({candidate,stageLabel,stage,record})=>{
              const businessGrant=grantForCandidate(candidate.id);
              const candidateLink=record?.candidateInviteLink?`${window.location.origin}${window.location.pathname}${record.candidateInviteLink}`:'';
              const ownFlow=[...flowFor(candidate),'已完成','已淘汰'];
              const event=record?calendarEvents.find(item=>item.id===record.eventId):undefined;
              const evaluation=record?evaluationFor(record,evaluations):undefined;
              const hasAiReport=Boolean(record&&(evaluation?.aiEvaluation||evaluation?.aiReportGeneratedAt||record.aiSummaryStatus==='generated'||record.reportGeneratedAt||record.aiScore!=null));
              const canRemind=Boolean(record&&!['completed','cancelled'].includes(record.status));
              const nextStageLabel=nextCandidateFlowStageLabel(stageLabel,candidate,positionFor(candidate));
              const processLabel=stage==='offer'?(pipeline[candidate.id]?.offerSent?'查看 Offer 确认状态':'发送 Offer 给候选人'):record?.status==='feedback-pending'?(stageFromRecord(record)==='business'?'提醒业务面试官提交评价':stageFromRecord(record)==='ai'?'查看 AI 报告生成进度':'提交 HR 面试评价并归档'):record?.status==='candidate-confirming'?'发送提醒请候选人确认时间':record&&['scheduled','rescheduled'].includes(record.status)?(stageFromRecord(record)==='ai'?'进入 AI 面试只读观察':stageFromRecord(record)==='business'?'通知业务参会人准时入场':'测试设备并进入 HR 面试'):stageTypeFromLabel(nextStageLabel)?`发起${displayFlowStageLabel(nextStageLabel)}邀约`:`打开候选人档案并确认进入「${displayFlowStageLabel(nextStageLabel||stageLabel)}」`;
              const canProcess=stage!=='completed'&&stage!=='rejected'&&!(record?.status==='feedback-pending'&&stageFromRecord(record)==='ai');
              return <tr id={`interview-row-${candidate.id}`} key={candidate.id} className={`align-middle transition ${focusedCandidateId===candidate.id?'bg-blue-50/70 ring-2 ring-inset ring-blue-200':'hover:bg-blue-50/20'}`}>
                <td className="px-3 py-4 text-center"><input type="checkbox" checked={selected.has(candidate.id)} onChange={()=>setSelected(prev=>{const n=new Set(prev);n.has(candidate.id)?n.delete(candidate.id):n.add(candidate.id);return n;})}/></td>
                <td className="px-3 py-4 text-center"><div className="mx-auto flex items-center justify-center gap-2"><button onClick={()=>setPinnedCandidates(prev=>prev.includes(candidate.id)?prev.filter(id=>id!==candidate.id):[candidate.id,...prev])} className={`flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border transition ${pinnedCandidates.includes(candidate.id)?'border-amber-200 bg-amber-50 text-amber-500':'border-slate-200 bg-white text-slate-300 hover:text-amber-500'}`} title={pinnedCandidates.includes(candidate.id)?'取消关注':'特别关注'} aria-label={pinnedCandidates.includes(candidate.id)?'取消关注':'特别关注'}><Star className={`h-4 w-4 ${pinnedCandidates.includes(candidate.id)?'fill-current':''}`}/></button><button onClick={()=>onOpenCandidateInterviewDetail(candidate.id)} className="group flex min-w-0 items-center gap-2"><span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-blue-600 text-sm font-black text-white">{candidate.avatar||candidate.name.slice(0,1)}</span><span className="min-w-0 text-left"><b className="block max-w-[76px] truncate text-[14px] text-slate-950 group-hover:text-blue-600">{candidate.name}</b>{pinnedCandidates.includes(candidate.id)&&<span className="text-[10px] font-bold text-amber-600">已关注</span>}</span></button></div></td>
                <td className="px-3 py-4 text-center"><div className="rounded-xl border border-slate-200 bg-slate-50/60 p-2.5 text-center"><p className="truncate text-sm font-black text-slate-900">{candidate.position}</p><button onClick={()=>setPositionHistoryCandidate(candidate)} className="mt-2 inline-flex items-center justify-center gap-1 text-xs font-black text-blue-600 hover:text-blue-800"><History className="h-3.5 w-3.5"/>岗位记录</button></div></td>
                <td className="px-3 py-4 text-center"><select value={stageLabel} onChange={e=>changeStageInOrder(candidate,e.target.value)} className={`h-9 w-full rounded-xl border px-2 text-center text-sm font-black ${stageColorClass(stageLabel)}`}>{ownFlow.map((label,index)=><option key={`${label}-${index}`} value={label}>{displayFlowStageLabel(label)}</option>)}</select></td>
                <td className="px-3 py-4 text-center">{record?<div className="flex flex-col items-center gap-1.5"><span className={`rounded-lg border px-2 py-1 text-xs font-bold ${stageClass(stageFromRecord(record))}`}>{STAGE_LABEL_MAP[stageFromRecord(record)]}</span><span className={`rounded-full px-2 py-1 text-xs font-bold ${statusClass(record.status)}`}>{STATUS_LABEL_MAP[record.status]}</span></div>:<div className="flex flex-col items-center gap-1"><span className="rounded-lg border border-slate-200 bg-slate-50 px-2 py-1 text-xs font-bold text-slate-500">未安排</span><span className="text-xs text-slate-400">—</span></div>}</td>
                <td className="px-2 py-4 text-center"><div className="flex flex-col items-center gap-1"><span className="rounded-md bg-blue-50 px-2 py-1 text-[11px] font-black text-blue-700">简历 {candidate.aiResumeScore||candidate.matchScore}</span>{record?<button type="button" onClick={()=>setScoreDetailCandidate(candidate)} title="面试评分" className="rounded-md bg-indigo-50 px-2 py-1 text-[11px] font-black text-indigo-700 ring-1 ring-indigo-100 transition hover:bg-indigo-100">面试 {record.combinedScore??record.aiScore??candidate.aiInterviewScore??'—'}</button>:<span className="rounded-md bg-slate-50 px-2 py-1 text-[11px] font-bold text-slate-400">面试 —</span>}</div></td>
                <td className="px-3 py-4 text-left"><p className="line-clamp-2 text-[11px] leading-5 text-slate-500">{evaluationSummary(record)}</p>{hasAiReport&&<button type="button" onClick={()=>setAiReportRecord(record!)} className="mt-1.5 inline-flex items-center gap-1 rounded-lg border border-violet-100 bg-violet-50 px-2.5 py-1.5 text-[11px] font-black text-violet-700 hover:bg-violet-100"><Sparkles className="h-3.5 w-3.5"/>AI评价</button>}</td>
                <td className="px-3 py-4"><div className="mx-auto flex max-w-[400px] flex-wrap justify-center gap-1.5">
                  <button onClick={()=>onOpenCandidateInterviewDetail(candidate.id)} className="inline-flex h-8 items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 text-[11px] font-black text-slate-700 hover:border-blue-200 hover:text-blue-700"><UserCheck className="h-3.5 w-3.5"/>档案</button>
                  <button onClick={()=>openBusinessGrant([candidate.id])} className={`inline-flex h-8 items-center gap-1 rounded-lg border px-2.5 text-[11px] font-black ${businessGrant?'border-emerald-200 bg-emerald-50 text-emerald-700':'border-cyan-200 bg-cyan-50 text-cyan-700'}`} title={businessGrant?`仅 ${businessGrant.departmentName} · ${businessGrant.reviewerName} 可查看，点击可改派或撤回`:'指定业务部门具体人员后，该人员才可查看'}><BriefcaseBusiness className="h-3.5 w-3.5"/>{businessGrant?businessGrant.reviewerName:'指定业务'}</button>
                  {canProcess&&<button onClick={()=>record&&['scheduled','rescheduled'].includes(record.status)&&['hr','ai'].includes(stageFromRecord(record))&&record.meetingMode!=='offline'?onEnterInterview?.(record):record?.status==='feedback-pending'&&stageFromRecord(record)==='hr'?setFeedbackModal({record,evaluation}):currentStageAction(candidate,stageLabel)} className="inline-flex h-8 items-center gap-1 rounded-lg border border-blue-200 bg-blue-50 px-2.5 text-[11px] font-black text-blue-700 hover:bg-blue-100"><Zap className="h-3.5 w-3.5"/>{processLabel}</button>}
                  {hasAiReport&&<button onClick={()=>setAiReportRecord(record!)} className="inline-flex h-8 items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 text-[11px] font-bold text-slate-700 hover:border-violet-200 hover:text-violet-700"><Sparkles className="h-3.5 w-3.5"/>AI报告</button>}
                  {candidateLink&&<button title="复制候选人面试链接" onClick={()=>void copyText(candidateLink).then(ok=>setToast(ok?'候选人链接已复制':'复制失败'))} className="inline-flex h-8 items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 text-[11px] font-bold text-slate-700"><Copy className="h-3.5 w-3.5"/>候选人链接</button>}
                  {canRemind&&<button onClick={()=>currentStageAction(candidate,stageLabel)} className="inline-flex h-8 items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 text-[11px] font-bold text-slate-700"><BellRing className="h-3.5 w-3.5"/>提醒</button>}
                  {record&&['scheduled','rescheduled','change-requested'].includes(record.status)&&onEditInterview&&<button onClick={()=>onEditInterview(record)} className="inline-flex h-8 items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 text-[11px] font-bold text-slate-700"><CalendarClock className="h-3.5 w-3.5"/>调时间</button>}
                  {activeHistoryFor(candidate.id)&&<button onClick={()=>setWithdrawConfirm({candidateIds:[candidate.id],label:`撤回 ${candidate.name} 的最近一次流程推进`})} className="inline-flex h-8 items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 text-[11px] font-bold text-slate-700"><Undo2 className="h-3.5 w-3.5"/>撤回</button>}
                  {event?.attachments?.length?<button onClick={()=>setAttachmentEvent(event)} className="inline-flex h-8 items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 text-[11px] font-bold text-slate-700"><Paperclip className="h-3.5 w-3.5"/>附件 {event.attachments.length}</button>:null}
                  {record?.status==='completed'&&['passed','rejected'].includes(record.result)&&<button onClick={()=>setNotifyRecord(record)} className="inline-flex h-8 items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 text-[11px] font-bold text-slate-700"><Send className="h-3.5 w-3.5"/>通知</button>}
                  {record?.status==='scheduled'&&record.meetingMode==='offline'&&<span className="inline-flex h-8 items-center rounded-lg bg-amber-50 px-2.5 text-[11px] font-bold text-amber-700">线下面试</span>}
                </div></td>
              </tr>;
            })}</tbody>
          </table>
          {candidateRows.length===0&&<div className="p-14 text-center text-sm text-slate-400">暂无候选人</div>}
        </div>
        <div className="flex items-center justify-between border-t border-slate-100 px-5 py-3"><p className="text-xs text-slate-500">共 {candidateRows.length} 人</p><span className="text-[10px] text-slate-400">关注置顶 · 时间排序</span></div>
      </section>
    ) : (
      <>
        <CandidateFlowBoard rows={shown.map(({candidate,stageLabel})=>({candidate,stageLabel,flow:flowFor(candidate),records:records.filter(record=>record.candidateId===candidate.id),history:pipelineHistory.filter(item=>item.candidateId===candidate.id),pipeline:pipeline[candidate.id]}))} selected={selected} onToggleSelected={(candidateId)=>setSelected(prev=>{const next=new Set(prev);next.has(candidateId)?next.delete(candidateId):next.add(candidateId);return next;})} onOpenCandidate={(candidateId)=>onOpenCandidateInterviewDetail(candidateId)}/>
        <div className="flex items-center justify-between rounded-2xl bg-white px-5 py-4 shadow-sm ring-1 ring-slate-200"><p className="text-sm text-slate-500">第 {Math.min(page,pages)} / {pages} 页 · 共 {candidateRows.length} 人</p><div className="flex gap-2"><button disabled={page<=1} onClick={()=>setPage(p=>Math.max(1,p-1))} className="rounded-lg border border-slate-200 p-2.5 disabled:opacity-30"><ChevronLeft className="h-4 w-4"/></button><button disabled={page>=pages} onClick={()=>setPage(p=>Math.min(pages,p+1))} className="rounded-lg border border-slate-200 p-2.5 disabled:opacity-30"><ChevronRight className="h-4 w-4"/></button></div></div>
      </>
    )}

    {shareDialog&&<div className="fixed inset-0 z-[270] flex items-center justify-center bg-slate-950/45 p-4"><button className="absolute inset-0" onClick={()=>setShareDialog(null)} aria-label="关闭"/><section className="relative w-full max-w-xl rounded-3xl bg-white p-5 shadow-2xl"><div className="flex items-start justify-between gap-3"><div><h3 className="text-lg font-black text-slate-950">指定业务查阅人员</h3><p className="mt-1 text-xs leading-5 text-slate-500">本次将推送 {shareDialog.candidateIds.length} 份候选人简历。只有选中的业务人员可查看，其他人员及其他部门均不可见。</p></div><button onClick={()=>setShareDialog(null)} className="rounded-xl border border-slate-200 p-2 text-slate-500"><X className="h-4 w-4"/></button></div><div className="mt-4 rounded-2xl border border-cyan-100 bg-cyan-50/60 p-4"><label className="text-xs font-black text-cyan-900">业务部门 / 指定人员<select value={shareReviewerId} onChange={event=>setShareReviewerId(event.target.value)} className="mt-2 h-11 w-full rounded-xl border border-cyan-200 bg-white px-3 text-sm font-bold text-slate-800 outline-none"><option value="">请选择 HR 已添加并授权的业务人员</option>{businessReviewers.map(member=><option key={member.id} value={member.id}>{departmentName(member.departmentId)} · {member.name} · {member.phone}</option>)}</select></label><p className="mt-2 text-xs leading-5 text-cyan-700">人员来源：设置 → 组织架构。HR 需先填写姓名、手机号、所属部门，并授予“业务简历筛选”权限。</p></div><div className="mt-4 max-h-44 space-y-2 overflow-auto rounded-2xl border border-slate-200 p-3">{shareDialog.candidateIds.map(candidateId=>{const candidate=candidates.find(item=>item.id===candidateId);const grant=grantForCandidate(candidateId);return <div key={candidateId} className="flex items-center justify-between gap-3 rounded-xl bg-slate-50 px-3 py-2.5"><div><b className="text-sm text-slate-900">{candidate?.name||candidateId}</b><p className="mt-0.5 text-xs text-slate-400">{candidate?.position||'—'}</p></div><span className={`rounded-lg px-2 py-1 text-xs font-bold ${grant?'bg-emerald-50 text-emerald-700':'bg-slate-100 text-slate-400'}`}>{grant?`${grant.departmentName} · ${grant.reviewerName}`:'尚未推送'}</span></div>;})}</div><div className="mt-5 flex items-center justify-between gap-2"><button onClick={revokeBusinessGrant} disabled={!shareDialog.candidateIds.some(candidateId=>Boolean(grantForCandidate(candidateId)))} className="rounded-xl border border-rose-200 bg-rose-50 px-4 py-2.5 text-xs font-bold text-rose-700 disabled:opacity-30">撤回查阅权限</button><div className="flex gap-2"><button onClick={()=>setShareDialog(null)} className="rounded-xl border border-slate-200 px-4 py-2.5 text-xs font-bold text-slate-600">取消</button><button onClick={confirmBusinessGrant} disabled={!shareReviewerId} className="rounded-xl bg-cyan-600 px-4 py-2.5 text-xs font-black text-white disabled:bg-slate-300">确认指定并推送</button></div></div></section></div>}
    {scoreDetailCandidate&&<InterviewSituationModal candidate={scoreDetailCandidate} records={records} evaluations={evaluations} currentStage={stageLabelOf(scoreDetailCandidate)} responsibleName={responsibleNameFor(scoreDetailCandidate,stageLabelOf(scoreDetailCandidate),latestRecord(scoreDetailCandidate.id,records))} onClose={()=>setScoreDetailCandidate(null)}/>}
        {aiReportRecord&&(()=>{const ev=evaluationFor(aiReportRecord,evaluations);const candidate=candidates.find(item=>item.id===aiReportRecord.candidateId);const aiScore=ev?.aiScore??aiReportRecord.aiScore??'—';const combined=ev?.combinedScore??aiReportRecord.combinedScore??'—';const strengths=ev?.aiStrengths?.length?ev.aiStrengths:(candidate?.aiHighlights||[]);const risks=ev?.aiRisks?.length?ev.aiRisks:(candidate?.aiRisks||[]);const suggestion=aiReportRecord.result==='passed'?'建议推进':aiReportRecord.result==='rejected'?'建议淘汰':ev?.combinedEvaluation||'结合岗位要求与人工评价确认下一步';return <div className="fixed inset-0 z-[255] flex items-center justify-center bg-slate-950/45 p-4"><button className="absolute inset-0" onClick={()=>setAiReportRecord(null)}/><section className="relative max-h-[88vh] w-full max-w-2xl overflow-auto rounded-3xl bg-white p-6 shadow-2xl"><div className="flex items-start justify-between gap-3"><div><div className="flex items-center gap-2"><Sparkles className="h-5 w-5 text-violet-600"/><h3 className="text-lg font-black text-slate-950">AI面试报告</h3></div><p className="mt-1 text-xs text-slate-400">{aiReportRecord.candidateName} · {aiReportRecord.positionTitle} · {aiReportRecord.interviewRound}</p></div><button onClick={()=>setAiReportRecord(null)} className="rounded-xl border border-slate-200 p-2 text-slate-500"><X className="h-4 w-4"/></button></div><div className="mt-4 grid gap-3 sm:grid-cols-3"><div className="rounded-2xl bg-violet-50 p-4"><p className="text-xs font-bold text-violet-500">AI评分</p><b className="mt-1 block text-2xl text-violet-700">{aiScore}</b></div><div className="rounded-2xl bg-blue-50 p-4"><p className="text-xs font-bold text-blue-500">综合评分</p><b className="mt-1 block text-2xl text-blue-700">{combined}</b></div><div className="rounded-2xl bg-slate-50 p-4"><p className="text-xs font-bold text-slate-400">招聘建议</p><b className="mt-1 block text-base text-slate-900">{suggestion}</b></div></div><div className="mt-4 rounded-2xl border border-slate-200 p-4"><p className="text-xs font-black text-slate-500">综合评价</p><p className="mt-2 text-sm leading-7 text-slate-700">{ev?.aiEvaluation||ev?.combinedEvaluation||aiReportRecord.combinedEvaluation||'暂无AI评价'}</p></div><div className="mt-3 grid gap-3 md:grid-cols-2"><div className="rounded-2xl border border-emerald-100 bg-emerald-50/60 p-4"><p className="text-xs font-black text-emerald-700">优势</p><div className="mt-2 space-y-1.5 text-sm text-slate-700">{strengths.length?strengths.map((item,index)=><p key={`${item}-${index}`}>• {item}</p>):<p>暂无</p>}</div></div><div className="rounded-2xl border border-amber-100 bg-amber-50/60 p-4"><p className="text-xs font-black text-amber-700">风险</p><div className="mt-2 space-y-1.5 text-sm text-slate-700">{risks.length?risks.map((item,index)=><p key={`${item}-${index}`}>• {item}</p>):<p>暂无</p>}</div></div></div></section></div>})()}
<NotificationDrawer
      isOpen={reminderCenterOpen}
      onClose={()=>setReminderCenterOpen(false)}
      notifications={reminderNotifications}
      onMarkRead={markReminderRead}
      onMarkAllRead={markAllRemindersRead}
      onNotificationClick={locateReminderCandidate}
      onSettings={()=>{setReminderCenterOpen(false);setConfigPanel('reminder');}}
      settingsLabel="提醒设置"
    />
{configPanel&&<div className="fixed inset-0 z-[260] flex items-center justify-center bg-slate-950/45 p-4"><button className="absolute inset-0" onClick={()=>setConfigPanel(null)}/><section className="relative max-h-[88vh] w-full max-w-5xl overflow-auto rounded-3xl bg-white p-5 shadow-2xl"><div className="sticky top-0 z-10 -mx-1 mb-4 flex items-center justify-between border-b border-slate-100 bg-white px-1 pb-4"><h3 className="text-lg font-black text-slate-950">提醒设置</h3><button onClick={()=>setConfigPanel(null)} className="rounded-xl border border-slate-200 p-2 text-slate-500"><X className="h-4 w-4"/></button></div><InterviewReminderSettingsPanel compact/></section></div>}


    {attachmentEvent&&<div className="fixed inset-0 z-[280] flex items-center justify-center bg-slate-950/45 p-4"><button className="absolute inset-0" onClick={()=>setAttachmentEvent(null)}/><section className="relative w-full max-w-lg rounded-3xl bg-white p-5 shadow-2xl"><div className="flex items-start justify-between gap-3"><div><h3 className="text-lg font-black text-slate-950">面试附件</h3><p className="mt-1 text-xs text-slate-500">{attachmentEvent.candidateName} · {attachmentEvent.positionTitle} · {attachmentEvent.interviewRound}</p></div><button onClick={()=>setAttachmentEvent(null)} className="rounded-xl border border-slate-200 p-2 text-slate-500"><X className="h-4 w-4"/></button></div><div className="mt-4 space-y-2">{attachmentEvent.attachments?.map(item=><div key={item.id} className="flex items-center gap-3 rounded-2xl border border-slate-200 p-3"><span className="flex h-9 w-9 items-center justify-center rounded-xl bg-violet-50 text-violet-600"><Paperclip className="h-4 w-4"/></span><div className="min-w-0 flex-1"><p className="truncate text-sm font-bold text-slate-800">{item.name}</p><p className="mt-0.5 text-xs text-slate-400">{item.type||'文件'} · {item.size?`${Math.max(1,Math.round(item.size/1024))} KB`:'大小未知'}</p></div><button onClick={()=>setToast(`正在查看：${item.name}`)} className="rounded-lg border border-violet-200 bg-violet-50 px-3 py-2 text-xs font-bold text-violet-700">查看</button></div>)}</div></section></div>}
    {positionHistoryCandidate&&<div className="fixed inset-0 z-[300] flex items-center justify-center bg-slate-950/45 p-4"><button className="absolute inset-0" onClick={()=>setPositionHistoryCandidate(null)}/><section className="relative w-full max-w-3xl overflow-hidden rounded-3xl bg-white shadow-2xl"><header className="flex items-start justify-between border-b border-slate-100 px-5 py-4"><div><div className="flex items-center gap-2"><BriefcaseBusiness className="h-5 w-5 text-blue-600"/><h3 className="text-lg font-black text-slate-950">投递 / 匹配岗位记录</h3></div></div><button onClick={()=>setPositionHistoryCandidate(null)} className="rounded-xl p-2 text-slate-400 hover:bg-slate-100"><X className="h-4 w-4"/></button></header><div className="p-5"><label className="block text-xs font-bold text-slate-500">当前岗位<select value={positionHistoryCandidate.position} onChange={e=>updateCurrentPosition(positionHistoryCandidate,e.target.value)} className="mt-2 h-11 w-full rounded-xl border border-blue-200 bg-blue-50/40 px-3 text-sm font-black text-slate-800">{positions.map(position=><option key={position.id} value={position.title}>{position.title}</option>)}{!positions.some(position=>position.title===positionHistoryCandidate.position)&&<option value={positionHistoryCandidate.position}>{positionHistoryCandidate.position}</option>}</select></label><div className="mt-5 overflow-hidden rounded-2xl border border-slate-200"><table className="w-full text-left text-sm"><thead className="bg-slate-50 text-xs font-black text-slate-500"><tr><th className="px-4 py-3">岗位</th><th className="px-4 py-3">AI评分</th><th className="px-4 py-3">匹配度</th><th className="px-4 py-3">流程/状态</th><th className="px-4 py-3">更新时间</th></tr></thead><tbody className="divide-y divide-slate-100">{positionEntries(positionHistoryCandidate).map((item,index)=><tr key={`${item.positionId}-${index}`}><td className="px-4 py-3"><b className="text-slate-900">{item.positionTitle}</b>{item.positionTitle===positionHistoryCandidate.position&&<span className="ml-2 rounded-full bg-emerald-50 px-2 py-0.5 text-xs font-black text-emerald-700">当前</span>}<p className="mt-1 text-xs text-slate-400">{item.department||'—'}</p></td><td className="px-4 py-3 font-black text-blue-700">{item.aiScore??'—'}</td><td className="px-4 py-3 font-bold text-slate-700">{item.matchRate??'—'}{item.matchRate!=null?'%':''}</td><td className="px-4 py-3 text-slate-600">{item.stageStatus||'—'}</td><td className="px-4 py-3 text-xs text-slate-500">{item.updatedTime||'—'}</td></tr>)}</tbody></table></div></div></section></div>}
    {withdrawConfirm&&<div className="fixed inset-0 z-[310] flex items-center justify-center bg-slate-950/45 p-4"><button className="absolute inset-0" onClick={()=>setWithdrawConfirm(null)}/><section className="relative w-full max-w-md rounded-3xl bg-white p-5 shadow-2xl"><h3 className="text-lg font-black text-slate-950">确认撤回</h3><p className="mt-2 text-sm leading-6 text-slate-600">{withdrawConfirm.label}。撤回后恢复最近一次推进前的流程状态，已经完成的历史面试、评价和流程记录不会删除。</p><div className="mt-5 flex justify-end gap-2"><button onClick={()=>setWithdrawConfirm(null)} className="h-10 rounded-xl border border-slate-200 bg-white px-4 text-sm font-bold text-slate-600">取消</button><button onClick={executeWithdraw} className="h-10 rounded-xl bg-blue-600 px-4 text-sm font-black text-white hover:bg-blue-700">确定撤回</button></div></section></div>}
    {feedbackModal&&<FeedbackModal record={feedbackModal.record} evaluation={feedbackModal.evaluation} onClose={()=>setFeedbackModal(null)} onSaved={r=>{onUpdateRecord(r);setEvaluations(readStorage(INTERVIEW_EVALUATIONS_STORAGE_KEY,INITIAL_INTERVIEW_EVALUATIONS));}}/>}
    {notifyRecord&&<CandidateNotificationModal record={notifyRecord} candidate={candidates.find(c=>c.id===notifyRecord.candidateId)} onClose={()=>setNotifyRecord(null)} onSent={onUpdateRecord}/>}
    {toast&&<button onClick={()=>setToast('')} className="fixed bottom-6 right-6 z-[290] max-w-md rounded-2xl bg-slate-950 px-4 py-3 text-left text-sm font-bold text-white shadow-2xl">{toast}<span className="ml-2 text-white/50">点击关闭</span></button>}
  </div>;
}
