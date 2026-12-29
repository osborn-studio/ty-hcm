/* 招聘演示副本，已适配虚构数据与本地运行。 */
import React, { useState, useEffect } from 'react';
import {
  ArrowLeft,
  Download,
  Eye,
  Sparkles,
  Clock,
  Check,
  X,
  User,
  ShieldCheck,
  ChevronRight,
  AlertTriangle,
  ExternalLink,
  Github,
  Globe,
  FileText,
  Paperclip,
  CheckCircle2,
  Trash2,
  GitPullRequest,
  Sliders,
  HelpCircle,
  ArrowUp,
  ArrowDown,
  RotateCcw,
  Folder,
  Mail
} from 'lucide-react';
import { Candidate, JobPosition } from '../types';
import AIScoreDetailsModal from './AIScoreDetailsModal';
import DuplicateCheckDrawer from './DuplicateCheckDrawer';
import CandidateInterviewDetailView from './ai-interview/candidate-interview-detail-view';
import ScheduleModal from './ai-interview/schedule-modal';
import { BOOKING_RULES_STORAGE_KEY, INITIAL_INTERVIEW_EVALUATIONS, INITIAL_INTERVIEW_RECORDS, INTERVIEW_EVALUATIONS_STORAGE_KEY, RECORDS_STORAGE_KEY, EVENTS_STORAGE_KEY, INITIAL_INTERVIEW_EVENTS } from './ai-interview/interview-data';
import { BookingRuleFormValue, InterviewEvaluation, InterviewRecord, InterviewRound, InterviewEvent, ScheduleFormValue } from './ai-interview/interview-types';
import { readOrganization } from './ai-interview/organization-data';
import { broadStageFromLabel, inferDepartmentInterviewerIds, recordStageType, roundFromStageLabel, stageTypeFromLabel } from './ai-interview/interview-flow-utils';
import { canonicalizeRecruitingStage, expandRecruitingStagesForRuntime, stageConfigForRuntimeLabel } from './ai-interview/recruiting-flow-template-utils';
import { readDefaultResumeTemplateId, readResumeTemplates } from './ai-interview/resume-template-utils';
import { collectInterviewBadCase, inferResumeRejectionSignals } from './ai-interview/bad-case-utils';

async function copyTextWithFallback(text: string) {
  try { if (navigator.clipboard && window.isSecureContext) { await navigator.clipboard.writeText(text); return true; } } catch {}
  try { const area=document.createElement('textarea'); area.value=text; area.style.position='fixed'; area.style.opacity='0'; document.body.appendChild(area); area.focus(); area.select(); const ok=document.execCommand('copy'); area.remove(); return ok; } catch { return false; }
}

function parseEducation(educationStr: string): string[] {
  if (!educationStr) return ['未注明学校', '本科'];
  const separators = [/ • /, / · /, / - /, /•/, /·/, /-/, /  */];
  for (const sep of separators) {
    const parts = educationStr.split(sep).map(p => p.trim()).filter(Boolean);
    if (parts.length >= 2) {
      return parts;
    }
  }
  return [educationStr, '本科'];
}

function maskPhone(phone: string): string {
  if (!phone) return '暂无联系电话';
  const clean = phone.trim();
  if (clean.length < 7) return clean;
  return clean.slice(0, 3) + '****' + clean.slice(-4);
}

function maskEmail(email: string): string {
  if (!email) return '暂无邮箱';
  const clean = email.trim();
  const atIndex = clean.indexOf('@');
  if (atIndex <= 3) return clean;
  const local = clean.slice(0, atIndex);
  const domain = clean.slice(atIndex);
  const maskLen = Math.min(8, Math.max(3, Math.floor(local.length / 2)));
  return local.slice(0, maskLen) + '***' + domain;
}

interface ResumeDetailViewProps {
  candidate: Candidate;
  allCandidates: Candidate[];
  onSelectCandidate: (cand: Candidate) => void;
  onClose: () => void;
  onUpdateCandidate: (updatedCand: Candidate) => void;
  onGenerateProfile?: (candId: string) => void;
  currentRole?: 'admin' | 'hr' | 'hiring_manager' | 'interviewer' | 'supplier';
  lang?: 'zh' | 'en';
  initialOpenAiModal?: boolean;
  initialOpenDupDrawer?: boolean;
  initialOpenInterviewDetail?: boolean;
  initialInterviewRecordId?: string;
  customEvaluation?: any;
  searchKeywords?: string[];
  recruitingStages?: string[];
  resumeTemplateId?: string;
  allPositions?: any[];
  businessEvaluationSlot?: React.ReactNode;
}

export default function ResumeDetailView({
  candidate,
  allCandidates,
  onSelectCandidate,
  onClose,
  onUpdateCandidate,
  lang = 'zh',
  initialOpenAiModal = false,
  initialOpenDupDrawer = false,
  initialOpenInterviewDetail = false,
  initialInterviewRecordId = '',
  customEvaluation,
  searchKeywords = [],
  recruitingStages,
  resumeTemplateId,
  allPositions = [],
  currentRole = 'hr',
  businessEvaluationSlot
}: ResumeDetailViewProps) {
  const isBusinessView = currentRole === 'hiring_manager' || currentRole === 'interviewer';
  const resumeTemplates = readResumeTemplates();
  const activeResumeTemplate = resumeTemplates.find(item => item.id === resumeTemplateId)
    || resumeTemplates.find(item => item.id === readDefaultResumeTemplateId())
    || resumeTemplates[0];
  const resumeSectionEnabled = (section: string) => !activeResumeTemplate || activeResumeTemplate.sections.includes(section);

  // Custom keyword highlighter
  const highlightText = (text: string | undefined): React.ReactNode => {
    if (!text) return '';
    if (!searchKeywords || searchKeywords.length === 0) return <span>{text}</span>;

    const escKeywords = searchKeywords.map(kw => kw.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).filter(Boolean);
    if (escKeywords.length === 0) return <span>{text}</span>;

    const regex = new RegExp(`(${escKeywords.join('|')})`, 'gi');
    const parts = text.split(regex);

    return (
      <>
        {parts.map((part, i) => {
          const isMatch = searchKeywords.some(kw => kw.toLowerCase() === part.toLowerCase());
          return isMatch ? (
            <mark key={i} className="bg-blue-50 text-blue-700 px-1 rounded font-bold border border-blue-100/50">
              {part}
            </mark>
          ) : (
            <span key={i}>{part}</span>
          );
        })}
      </>
    );
  };

  // Tab within Standard Resume (standardized profile main view)
  const [activeTab, setActiveTab] = useState<'standard' | 'original'>('standard');
  const [detailActiveTab, setDetailActiveTab] = useState<'basic' | 'parse' | 'positions'>('basic');
  const [selectedVersion, setSelectedVersion] = useState<string>('V2 (最新同步版)');
  const [showMergePrompt, setShowMergePrompt] = useState<boolean>(false);
  const [isMerged, setIsMerged] = useState<boolean>(candidate.dedupStatus === 'merged');

  // Modal / Drawer open states
  const [isAiModalOpen, setIsAiModalOpen] = useState(initialOpenAiModal);
  const [isDupDrawerOpen, setIsDupDrawerOpen] = useState(initialOpenDupDrawer);
  const [isInterviewDetailOpen, setIsInterviewDetailOpen] = useState(initialOpenInterviewDetail);
  const [selectedInterviewRecordId, setSelectedInterviewRecordId] = useState<string>(initialInterviewRecordId || '');
  const [showTransferModal, setShowTransferModal] = useState(false);
  const [selectedFolderId, setSelectedFolderId] = useState('all');

  // Interview arrangement popup modal
  const [showInterviewModal, setShowInterviewModal] = useState(false);
  const [arrangeInterviewType, setArrangeInterviewType] = useState<'business' | 'hr' | 'ai'>('ai');
  const [arrangeInterviewRound, setArrangeInterviewRound] = useState<InterviewRound>('一面');
  const [notifyCandidatePlatform, setNotifyCandidatePlatform] = useState(true);
  const [notifyCandidateEmail, setNotifyCandidateEmail] = useState(true);
  const [notifyBusinessInterviewer, setNotifyBusinessInterviewer] = useState(true);
  const [candidateEmailInput, setCandidateEmailInput] = useState('');
  const [interviewerAssignmentMode, setInterviewerAssignmentMode] = useState<'pool' | 'fixed'>('pool');
  const [selectedInterviewerIds, setSelectedInterviewerIds] = useState<string[]>([]);

  const [liveInterviewRecords, setLiveInterviewRecords] = useState<InterviewRecord[]>(() => {
    try { return JSON.parse(localStorage.getItem(RECORDS_STORAGE_KEY) || JSON.stringify(INITIAL_INTERVIEW_RECORDS)); } catch { return INITIAL_INTERVIEW_RECORDS; }
  });
  const [liveInterviewEvaluations, setLiveInterviewEvaluations] = useState<InterviewEvaluation[]>(() => {
    try { return JSON.parse(localStorage.getItem(INTERVIEW_EVALUATIONS_STORAGE_KEY) || JSON.stringify(INITIAL_INTERVIEW_EVALUATIONS)); } catch { return INITIAL_INTERVIEW_EVALUATIONS; }
  });
  const [businessResumeFeedback, setBusinessResumeFeedback] = useState<{ evaluation: string; decision?: any }>(() => {
    let decision: any;
    try {
      const decisions = JSON.parse(localStorage.getItem('s_ai_business_resume_decisions_v1') || '[]');
      decision = decisions.find((item: any) => item.candidateId === candidate.id);
    } catch { decision = undefined; }
    return { evaluation: localStorage.getItem(`s_ai_business_resume_eval_${candidate.id}`) || '', decision };
  });

  useEffect(() => {
    const reloadInterviewRecords = () => {
      try { setLiveInterviewRecords(JSON.parse(localStorage.getItem(RECORDS_STORAGE_KEY) || JSON.stringify(INITIAL_INTERVIEW_RECORDS))); } catch { setLiveInterviewRecords(INITIAL_INTERVIEW_RECORDS); }
      try { setLiveInterviewEvaluations(JSON.parse(localStorage.getItem(INTERVIEW_EVALUATIONS_STORAGE_KEY) || JSON.stringify(INITIAL_INTERVIEW_EVALUATIONS))); } catch { setLiveInterviewEvaluations(INITIAL_INTERVIEW_EVALUATIONS); }
    };
    window.addEventListener('s-ai-interview:records-changed', reloadInterviewRecords as EventListener);
    window.addEventListener('storage', reloadInterviewRecords);
    return () => {
      window.removeEventListener('s-ai-interview:records-changed', reloadInterviewRecords as EventListener);
      window.removeEventListener('storage', reloadInterviewRecords);
    };
  }, []);

  useEffect(() => {
    const reloadBusinessResumeFeedback = () => {
      let decision: any;
      try {
        const decisions = JSON.parse(localStorage.getItem('s_ai_business_resume_decisions_v1') || '[]');
        decision = decisions.find((item: any) => item.candidateId === candidate.id);
      } catch { decision = undefined; }
      setBusinessResumeFeedback({
        evaluation: localStorage.getItem(`s_ai_business_resume_eval_${candidate.id}`) || '',
        decision
      });
    };
    reloadBusinessResumeFeedback();
    window.addEventListener('storage', reloadBusinessResumeFeedback);
    window.addEventListener('s-ai-interview:business-resume-evaluation', reloadBusinessResumeFeedback as EventListener);
    window.addEventListener('s-ai-interview:business-resume-decision', reloadBusinessResumeFeedback as EventListener);
    return () => {
      window.removeEventListener('storage', reloadBusinessResumeFeedback);
      window.removeEventListener('s-ai-interview:business-resume-evaluation', reloadBusinessResumeFeedback as EventListener);
      window.removeEventListener('s-ai-interview:business-resume-decision', reloadBusinessResumeFeedback as EventListener);
    };
  }, [candidate.id]);

  const configuredCandidateFlow = expandRecruitingStagesForRuntime(
    recruitingStages && recruitingStages.length > 0
      ? recruitingStages
      : ['HR简历筛选', 'AI面试', 'HR面试', '业务部门简历筛选', '业务部门面试', 'Offer', '待入职']
  );
  const candidatePipelineFromStorage = () => {
    try { return JSON.parse(localStorage.getItem('s_ai_candidate_pipeline_v1') || '{}')?.[candidate.id]; } catch { return undefined; }
  };
  const matchRuntimeStage = (value?: string) => {
    if (!value) return undefined;
    if (configuredCandidateFlow.includes(value)) return value;
    const canonical = canonicalizeRecruitingStage(value);
    const round = /面/.test(value) ? roundFromStageLabel(value) : '';
    return configuredCandidateFlow.find(stage => canonicalizeRecruitingStage(stage) === canonical && (!round || roundFromStageLabel(stage) === round))
      || configuredCandidateFlow.find(stage => canonicalizeRecruitingStage(stage) === canonical);
  };
  const inferStageFromCandidate = () => {
    const stored = candidatePipelineFromStorage();
    const storedStage = matchRuntimeStage(stored?.stageLabel);
    if (storedStage) return storedStage;
    if (candidate.status === 'rejected') return '淘汰';
    if (candidate.status === 'archived') return '沉淀企业人才库';
    if (candidate.status === 'offer') return configuredCandidateFlow.find(stage => broadStageFromLabel(stage) === 'offer') || 'Offer';
    if (candidate.status === 'onboarded') return configuredCandidateFlow.find(stage => broadStageFromLabel(stage) === 'completed') || '待入职';
    if (candidate.status === 'interview') return configuredCandidateFlow.find(stage => ['ai_interview','hr_round1','business_review','business_round2'].includes(broadStageFromLabel(stage))) || configuredCandidateFlow[0];
    return configuredCandidateFlow[0] || 'HR简历筛选';
  };
  const [activeStep, setActiveStep] = useState<string>(() => inferStageFromCandidate());

  const roundRank = (value: string) => {
    const labels = ['一面','二面','三面','四面','五面','六面','七面','八面','九面','十面'];
    const index = labels.findIndex(label => value.includes(label));
    return index < 0 ? 99 : index + 1;
  };
  const candidateInterviewRecords = liveInterviewRecords
    .filter(record => record.candidateId === candidate.id)
    .sort((a, b) => roundRank(a.interviewRound) - roundRank(b.interviewRound) || (a.interviewTime || '').localeCompare(b.interviewTime || ''));
  let candidateInterviewEvents: InterviewEvent[] = [];
  try { candidateInterviewEvents = (JSON.parse(localStorage.getItem(EVENTS_STORAGE_KEY) || JSON.stringify(INITIAL_INTERVIEW_EVENTS)) as InterviewEvent[]).filter(item => item.candidateId === candidate.id); } catch { candidateInterviewEvents = INITIAL_INTERVIEW_EVENTS.filter(item => item.candidateId === candidate.id); }
  const candidateProcessTimeline = (() => {
    let history:any[]=[];
    try { history=JSON.parse(localStorage.getItem('s_ai_candidate_pipeline_history_v1')||'[]'); } catch { history=[]; }
    const interviewItems=candidateInterviewRecords.map(record=>{
      const relatedEvent=candidateInterviewEvents.find(item=>item.id===record.eventId);
      const extra=[record.meetingMode==='offline'?`线下：${record.offlineAddress||relatedEvent?.offlineAddress||relatedEvent?.location||'地址待确认'}`:record.meetingMode==='online'?'在线视频':'',relatedEvent?.note?`内部备注：${relatedEvent.note}`:'',relatedEvent?.attachments?.length?`附件：${relatedEvent.attachments.map(item=>item.name).join('、')}`:''].filter(Boolean).join(' · ');
      return {
        id:`interview-${record.id}`,
        at:record.interviewTime || '',
        title:`${record.interviewRound} · ${record.interviewStageType==='business'?'业务部门面试':record.interviewStageType==='ai'?'AI面试':'HR面试'}`,
        detail:`${record.interviewer} · ${record.status==='completed'?'已完成':record.status==='feedback-pending'?'待评价':record.status==='candidate-confirming'?'待候选人选时':record.status==='scheduled'?'待面试':'流程更新'}${extra?` · ${extra}`:''}`
      };
    });
    const stageItems=history.filter(item=>item.candidateId===candidate.id&&!item.undoneAt).map(item=>({
      id:`flow-${item.id}`,
      at:item.createdAt || item.to?.updatedAt || '',
      title:`流程：${item.from?.stageLabel||'开始'} → ${item.to?.stageLabel||'—'}`,
      detail:item.action || (item.authority==='manual'?'人工调整':'系统流转')
    }));
    return [...interviewItems,...stageItems].filter(item=>item.at).sort((a,b)=>String(b.at).localeCompare(String(a.at)));
  })();
  const hasInterviewOutcome = candidateInterviewRecords.some(record =>
    ['feedback-pending', 'completed'].includes(record.status) || record.aiSummaryStatus === 'generated' || Boolean(record.reportGeneratedAt)
  );
  useEffect(() => {
    if (initialInterviewRecordId) { setSelectedInterviewRecordId(initialInterviewRecordId); setIsInterviewDetailOpen(true); }
  }, [initialInterviewRecordId, candidate.id]);
  const interviewEvaluationFor = (record: InterviewRecord) => {
    const eventId = record.eventId || record.id.replace(/^record-/, '');
    return liveInterviewEvaluations.find(item => item.eventId === eventId);
  };
  const latestCandidateInterviewEvaluation = candidateInterviewRecords.slice().reverse().map(record => interviewEvaluationFor(record)).find(Boolean);
  const downloadInterviewRecordReport = (record: InterviewRecord) => {
    const ev = interviewEvaluationFor(record);
    if (!ev && record.aiSummaryStatus !== 'generated' && !record.reportGeneratedAt) { alert('本轮面试报告尚未生成。'); return; }
    const typeLabel = record.interviewStageType === 'business' ? '业务部门面试' : record.interviewStageType === 'ai' ? 'AI面试' : 'HR面试';
    const resultText = record.result === 'passed' ? '通过' : record.result === 'rejected' ? '不通过' : record.result === 'pending' ? '待定' : '待确认';
    const lines = [`${candidate.name} · ${record.interviewRound}面试报告`, `岗位：${candidate.position}`, `面试类型：${typeLabel}`, `面试时间：${record.interviewTime}`, `面试官：${record.interviewer}`, `本轮结果：${resultText}`, '', '【AI 面试评价】', ev?.aiEvaluation || '—', '', '【面试官评价】', ev?.humanEvaluation || ev?.processNotes || '未填写人工评价，采用 AI 面试总结作为本轮评价正文。'];
    const blob = new Blob([lines.join('\n')], { type: 'text/plain;charset=utf-8' }); const url = URL.createObjectURL(blob); const a = document.createElement('a'); a.href = url; a.download = `${candidate.name}-${record.interviewRound}-${typeLabel}-面试报告.txt`; document.body.appendChild(a); a.click(); a.remove(); URL.revokeObjectURL(url);
  };
  const activeInterviewRecord = candidateInterviewRecords.find(record => ['candidate-confirming','scheduled','rescheduled','change-requested','feedback-pending'].includes(record.status));
  const currentFlowIndex = configuredCandidateFlow.indexOf(activeStep);
  const activeStageType = stageTypeFromLabel(activeStep);
  const activeStageRound = activeStageType && activeStageType !== 'ai' ? roundFromStageLabel(activeStep) : '';
  const activeStageCompleted = Boolean(activeStageType && candidateInterviewRecords.some(record =>
    record.status === 'completed'
    && recordStageType(record) === activeStageType
    && (activeStageType === 'ai' || !activeStageRound || record.interviewRound === activeStageRound)
  ));
  const candidateNextInterviewStage = activeInterviewRecord ? null : (
    activeStageType && !activeStageCompleted
      ? activeStep
      : configuredCandidateFlow.slice(Math.max(0, currentFlowIndex + 1)).find(stage => Boolean(stageTypeFromLabel(stage))) || null
  );
  const nextInterviewRound: InterviewRound | null = candidateNextInterviewStage
    ? (roundFromStageLabel(candidateNextInterviewStage) as InterviewRound)
    : null;
  const nextInterviewStageType = candidateNextInterviewStage ? stageTypeFromLabel(candidateNextInterviewStage) : null;
  const candidateBookingRules: BookingRuleFormValue[] = (() => { try { return JSON.parse(localStorage.getItem(BOOKING_RULES_STORAGE_KEY) || '[]'); } catch { return []; } })();
  const candidatePositionMatch = allPositions.find((p: any) => p.id === candidate.position || p.title === candidate.position);
  const configuredNextInterviewRule = nextInterviewRound && nextInterviewStageType
    ? candidateBookingRules.find(rule => (rule.positionId === candidatePositionMatch?.id || rule.positionTitle === candidate.position) && rule.interviewStageType === nextInterviewStageType && rule.interviewStage.includes(nextInterviewRound))
      || candidateBookingRules.find(rule => (rule.positionId === candidatePositionMatch?.id || rule.positionTitle === candidate.position) && rule.interviewStageType === nextInterviewStageType)
    : undefined;
  const interviewOrganization = readOrganization();
  const profileScheduleEvents: InterviewEvent[] = (()=>{try{return JSON.parse(localStorage.getItem(EVENTS_STORAGE_KEY)||JSON.stringify(INITIAL_INTERVIEW_EVENTS));}catch{return INITIAL_INTERVIEW_EVENTS;}})();
  const handleProfileScheduleSubmit=(form:ScheduleFormValue)=>{
    const position=(allPositions as JobPosition[]).find(item=>item.id===form.positionId)||(allPositions as JobPosition[]).find(item=>item.title===form.positionTitle);
    const flow=position?expandRecruitingStagesForRuntime(position.recruitingStages||[]):configuredCandidateFlow;
    const runtime=flow.find(label=>stageTypeFromLabel(label)===form.interviewStageType&&(form.interviewStageType==='ai'||roundFromStageLabel(label)===form.interviewRound));
    const config=position&&runtime?stageConfigForRuntimeLabel(position.recruitingStages||[],position.recruitingStageConfigs,runtime):undefined;
    const candidateSelect=!config||config.bookingMode!=='hr-schedule';
    const token=`profile-${candidate.id}-${Date.now().toString(36)}`;
    const link=`#/candidate-interview?token=${encodeURIComponent(token)}&candidateId=${encodeURIComponent(candidate.id)}&positionId=${encodeURIComponent(form.positionId)}&interviewType=${form.interviewStageType}&round=${encodeURIComponent(form.interviewRound)}`;
    const role=form.interviewStageType==='business'?'业务面试官':form.interviewStageType==='ai'?'AI面试官':'HR';
    if(candidateSelect){
      const record:InterviewRecord={id:`record-${token}`,candidateId:candidate.id,candidateName:candidate.name,source:'候选人档案发起',positionTitle:form.positionTitle||candidate.position,interviewRound:form.interviewRound,interviewer:form.interviewStageType==='ai'?'世纪云猎 AI 面试官':(config?.interviewerAssignment==='manual'?form.interviewer:'待候选人选时后按空闲自动分配'),interviewerRole:role,interviewTime:'待候选人选择',durationMinutes:form.interviewStageType==='business'?60:45,status:'candidate-confirming',result:'none',aiSummaryStatus:'pending',interviewStageType:form.interviewStageType,meetingMode:form.meetingMode,offlineAddress:form.meetingMode==='offline'?form.location:undefined,bookingMode:'candidate-select',interviewerAssignment:config?.interviewerAssignment||'auto-pool',candidateInviteLink:link};
      const next=[record,...liveInterviewRecords.filter(item=>!(item.candidateId===candidate.id&&item.status==='candidate-confirming'&&item.interviewStageType===form.interviewStageType&&item.interviewRound===form.interviewRound))];
      localStorage.setItem(RECORDS_STORAGE_KEY,JSON.stringify(next));setLiveInterviewRecords(next);void copyTextWithFallback(`${window.location.origin}${window.location.pathname}${link}`);
    }else{
      const id=`event-profile-${Date.now()}`;const event:InterviewEvent={id,type:'candidate-interview',title:`${candidate.name} · ${form.positionTitle||candidate.position}`,date:form.date,startTime:form.startTime,endTime:form.endTime,candidateId:candidate.id,candidateName:candidate.name,positionId:form.positionId,positionTitle:form.positionTitle||candidate.position,interviewRound:form.interviewRound,interviewStageType:form.interviewStageType,interviewer:form.interviewStageType==='ai'?'AI 面试官':form.interviewer,interviewerIds:form.interviewerIds,participantIds:form.interviewerIds,meetingMode:form.meetingMode,offlineAddress:form.meetingMode==='offline'?form.location:undefined,location:form.meetingMode==='offline'?`线下 · ${form.location}`:'世纪云猎视频面试间 · 系统会议间',meetingLink:form.meetingMode==='online'?link:undefined,candidateBookingLink:link,status:'scheduled',source:'hr-created',note:form.internalNote,attachments:form.attachments,candidateNoticeChannels:form.candidateNoticeChannels,interviewerNoticeChannels:form.interviewerNoticeChannels,createdByCurrentHr:true};
      const allEvents=profileScheduleEvents.filter(item=>item.id!==id);localStorage.setItem(EVENTS_STORAGE_KEY,JSON.stringify([...allEvents,event]));
      const record:InterviewRecord={id:`record-${id}`,eventId:id,candidateId:candidate.id,candidateName:candidate.name,source:'候选人档案发起',positionTitle:form.positionTitle||candidate.position,interviewRound:form.interviewRound,interviewer:event.interviewer||'',interviewerRole:role,interviewTime:`${form.date} ${form.startTime}`,durationMinutes:Math.max(30,(Number(form.endTime.slice(0,2))*60+Number(form.endTime.slice(3)))-(Number(form.startTime.slice(0,2))*60+Number(form.startTime.slice(3)))),status:'scheduled',result:'none',aiSummaryStatus:'pending',interviewStageType:form.interviewStageType,meetingMode:form.meetingMode,offlineAddress:event.offlineAddress,candidateInviteLink:link};
      const next=[record,...liveInterviewRecords];localStorage.setItem(RECORDS_STORAGE_KEY,JSON.stringify(next));setLiveInterviewRecords(next);
    }
    window.dispatchEvent(new CustomEvent('s-ai-interview:records-changed'));window.dispatchEvent(new CustomEvent('s-ai-interview:calendar-changed'));setShowInterviewModal(false);onUpdateCandidate({...candidate,status:'interview',updateTime:new Date().toLocaleDateString()});
  };
  const eligibleInterviewerIds = arrangeInterviewType === 'ai' ? [] : inferDepartmentInterviewerIds(candidatePositionMatch as JobPosition | undefined, interviewOrganization, arrangeInterviewType);
  const eligibleInterviewers = interviewOrganization.members.filter(member => eligibleInterviewerIds.includes(member.id) && member.employmentStatus === 'active' && member.canInterview !== false);
  useEffect(() => {
    if (!showInterviewModal || arrangeInterviewType === 'ai') { setSelectedInterviewerIds([]); return; }
    const configuredIds = configuredNextInterviewRule?.interviewerIds.filter(id => eligibleInterviewerIds.includes(id)) || [];
    setSelectedInterviewerIds(interviewerAssignmentMode === 'pool' ? (configuredIds.length ? configuredIds : eligibleInterviewerIds) : [configuredIds[0] || eligibleInterviewerIds[0]].filter(Boolean));
  }, [showInterviewModal, arrangeInterviewType, interviewerAssignmentMode, candidate.id, candidatePositionMatch?.id]);
  const downloadCompleteInterviewReport = () => {
    const finished = candidateInterviewRecords.filter(record => record.aiSummaryStatus === 'generated' || Boolean(record.reportGeneratedAt));
    if (!finished.length) { alert('当前尚无可下载的面试报告。'); return; }
    const lines = [`${candidate.name} · 完整面试报告`, `岗位：${candidate.position}`, '', ...finished.slice().sort((a,b)=>roundRank(a.interviewRound)-roundRank(b.interviewRound)).flatMap(record => { const ev=interviewEvaluationFor(record); return [`【${record.interviewRound} · ${record.interviewStageType==='business'?'业务部门面试':record.interviewStageType==='ai'?'AI面试':'HR面试'}】`, `时间：${record.interviewTime}`, `面试官：${record.interviewer}`, `AI评价：${ev?.aiEvaluation || '—'}`, `面试官评价：${ev?.humanEvaluation || ev?.processNotes || '未填写，采用AI评价'}`, `本轮结果：${record.result==='passed'?'通过':record.result==='rejected'?'不通过':record.result==='pending'?'待定':'待确认'}`, '']; })];
    const blob = new Blob([lines.join('\n')], { type: 'text/plain;charset=utf-8' }); const url=URL.createObjectURL(blob); const a=document.createElement('a'); a.href=url; a.download=`${candidate.name}-完整面试报告.txt`; document.body.appendChild(a); a.click(); a.remove(); URL.revokeObjectURL(url);
  };

  // HR & Interviewer Evaluation local editing states with permissions & timestamps
  const [isEditingHrEval, setIsEditingHrEval] = useState(false);
  const [hrEvalText, setHrEvalText] = useState(candidate.hrEvaluationText || '候选人离职动机合理，薪资期望在预算范围内（25K-30K），沟通顺畅，团队契合度极高。已完成基础背景与意向核实。');
  const [hrEvalResult, setHrEvalResult] = useState(candidate.hrEvaluationResult || '建议通过');

  const [isEditingInterviewerEval, setIsEditingInterviewerEval] = useState(false);
  const [interviewerEvalText, setInterviewerEvalText] = useState(candidate.interviewerEvaluationText || '精通分布式微服务重构与 BloomFilter 排重引擎设计，高并发实战回答透彻。建议给予 Senior/P7 职级 Offer。');
  const [interviewerEvalResult, setInterviewerEvalResult] = useState(candidate.interviewerEvaluationResult || '强烈推荐');

  const [interviewTimeInput, setInterviewTimeInput] = useState(candidate.interviewTime || '2026-07-31 14:00');
  const [isEditingInterviewTime, setIsEditingInterviewTime] = useState(false);
  const [showProcessTimeline, setShowProcessTimeline] = useState(false);

  useEffect(() => {
    setHrEvalText(candidate.hrEvaluationText || '候选人离职动机合理，薪资期望在预算范围内（25K-30K），沟通顺畅，团队契合度极高。已完成基础背景与意向核实。');
    setHrEvalResult(candidate.hrEvaluationResult || '建议通过');
    setInterviewerEvalText(candidate.interviewerEvaluationText || '精通分布式微服务重构与 BloomFilter 排重引擎设计，高并发实战回答透彻。建议给予 Senior/P7 职级 Offer。');
    setInterviewerEvalResult(candidate.interviewerEvaluationResult || '强烈推荐');
    setInterviewTimeInput(candidate.interviewTime || '2026-07-31 14:00');
  }, [candidate.id]);

  useEffect(() => {
    if (initialOpenAiModal) {
      setIsAiModalOpen(true);
    }
  }, [initialOpenAiModal, candidate.id]);

  useEffect(() => {
    if (initialOpenDupDrawer) {
      setIsDupDrawerOpen(true);
    }
  }, [initialOpenDupDrawer, candidate.id]);

  useEffect(() => {
    setIsInterviewDetailOpen(initialOpenInterviewDetail);
  }, [candidate.id, initialOpenInterviewDetail]);

  // Recruitment flow is sourced from the selected job position. Candidate-level changes only change this candidate's stage.
  const stageDescription = (stage: string) => {
    const broad = broadStageFromLabel(stage);
    if (broad === 'screening') return '简历筛选与岗位匹配';
    if (broad === 'ai_interview') return 'AI 自动邀约与面试';
    if (broad === 'hr_round1') return 'HR 面试与人工评价';
    if (broad === 'business_review') return '业务部门筛选简历并确认是否通过';
    if (broad === 'business_round2') return '部门面试官面试与评价';
    if (broad === 'offer') return '录用审批与 Offer 发放';
    if (broad === 'completed') return '入职与流程归档';
    return '岗位自定义招聘节点';
  };
  const [nodes, setNodes] = useState(() => [
    ...configuredCandidateFlow.map(name => ({ name, desc: stageDescription(name) })),
    { name: '沉淀企业人才库', desc: '保留为可再次激活的人才' },
    { name: '淘汰', desc: '终止本岗位招聘流程' }
  ]);

  useEffect(() => {
    const nextNodes = [
      ...configuredCandidateFlow.map(name => ({ name, desc: stageDescription(name) })),
      { name: '沉淀企业人才库', desc: '保留为可再次激活的人才' },
      { name: '淘汰', desc: '终止本岗位招聘流程' }
    ];
    setNodes(nextNodes);
    setActiveStep(inferStageFromCandidate());
  }, [candidate.id, candidate.status, JSON.stringify(recruitingStages || [])]);

  useEffect(() => {
    const syncPipeline = () => setActiveStep(inferStageFromCandidate());
    window.addEventListener('s-ai-interview:pipeline-changed', syncPipeline as EventListener);
    window.addEventListener('storage', syncPipeline);
    return () => {
      window.removeEventListener('s-ai-interview:pipeline-changed', syncPipeline as EventListener);
      window.removeEventListener('storage', syncPipeline);
    };
  }, [candidate.id, candidate.status, JSON.stringify(recruitingStages || [])]);

  const [isEditingOrder, setIsEditingOrder] = useState(false);
  const moveNodeUp = (_index?: number) => {};
  const moveNodeDown = (_index?: number) => {};
  const resetNodeOrder = () => setNodes([
    ...configuredCandidateFlow.map(name => ({ name, desc: stageDescription(name) })),
    { name: '沉淀企业人才库', desc: '保留为可再次激活的人才' },
    { name: '淘汰', desc: '终止本岗位招聘流程' }
  ]);

  const getNodeStatus = (nodeName: string) => {
    const nodeOrder = nodes.map(n => n.name);
    const currentIndex = nodeOrder.indexOf(activeStep);
    const nodeIndex = nodeOrder.indexOf(nodeName);
    if (activeStep === '淘汰') return nodeName === '淘汰' ? 'completed' : 'not_started';
    if (activeStep === '沉淀企业人才库') return nodeName === '沉淀企业人才库' ? 'completed' : 'not_started';
    if (nodeIndex < currentIndex) return 'completed';
    if (nodeIndex === currentIndex) return 'in_progress';
    return 'not_started';
  };

  const persistManualPipelineStage = (stageLabel: string) => {
    try {
      const key = 's_ai_candidate_pipeline_v1';
      const store = JSON.parse(localStorage.getItem(key) || '{}');
      store[candidate.id] = {
        ...(store[candidate.id] || {}),
        stage: broadStageFromLabel(stageLabel),
        stageLabel,
        updatedAt: new Date().toISOString(),
        note: '候选人档案由 HR / 业务手动推进',
        authority: 'manual',
        manualOverrideAt: new Date().toISOString()
      };
      localStorage.setItem(key, JSON.stringify(store));
      window.dispatchEvent(new CustomEvent('s-ai-interview:pipeline-changed'));
    } catch {}
  };

  const handleNodeClick = (nodeName: string) => {
    setActiveStep(nodeName);
    persistManualPipelineStage(nodeName);
    const stageType = stageTypeFromLabel(nodeName);
    if (stageType && stageType !== 'ai') {
      if (nextInterviewRound) {
        setArrangeInterviewRound(roundFromStageLabel(nodeName) as InterviewRound);
        setArrangeInterviewType(stageType);
        setShowInterviewModal(true);
      } else if (activeInterviewRecord) {
        alert(`当前${activeInterviewRecord.interviewRound}仍在推进，请先完成本轮。`);
      }
    }

    const broad = broadStageFromLabel(nodeName);
    let updatedStatus = candidate.status;
    if (nodeName === '淘汰') updatedStatus = 'rejected';
    else if (nodeName === '沉淀企业人才库') updatedStatus = 'archived';
    else if (broad === 'offer') updatedStatus = 'offer';
    else if (broad === 'completed') updatedStatus = 'onboarded';
    else if (['ai_interview','hr_round1','business_review','business_round2'].includes(broad)) updatedStatus = 'interview';
    else updatedStatus = 'resume_review';
    onUpdateCandidate({ ...candidate, status: updatedStatus });
  };

  const handleAdvanceProcess = () => {
    const flow = nodes.map(n => n.name).filter(name => !['沉淀企业人才库','淘汰'].includes(name));
    const currentIndex = flow.indexOf(activeStep);
    if (currentIndex < 0 || currentIndex >= flow.length - 1) {
      alert('当前已经是该岗位招聘流程的最后节点。');
      return;
    }
    const nextNode = flow[currentIndex + 1];
    handleNodeClick(nextNode);
    alert(`已按岗位招聘流程推进至：【${nextNode}】。`);
  };

  const handleMarkSuitable = () => {
    const currentIndex = configuredCandidateFlow.indexOf(activeStep);
    const nextNode = configuredCandidateFlow[Math.min(Math.max(currentIndex, 0) + 1, configuredCandidateFlow.length - 1)] || configuredCandidateFlow[0];
    handleNodeClick(nextNode);
    alert(`简历筛选已通过，并按岗位流程进入【${nextNode}】。`);
  };

  const handleMarkUnsuitable = () => {
    const reason=candidate.reviewerNotes?.trim() || candidate.aiRisks?.[0] || candidate.aiEvaluation?.riskWarnings?.[0] || 'HR确认该候选人简历不通过。';
    const signals=inferResumeRejectionSignals(candidate,reason);
    collectInterviewBadCase({id:`resume-bad-hr-${candidate.id}-${Date.now()}`,eventId:`resume-hr-${candidate.id}-${Date.now()}`,candidateId:candidate.id,candidateName:candidate.name,positionTitle:candidate.position,interviewRound:'HR简历筛选',interviewerRole:'HR',interviewerName:'招聘HR',humanEvaluation:reason,aiEvaluation:candidate.aiSummary||'AI简历评价作为辅助证据',createdAt:new Date().toISOString(),promptTarget:'resume-screening',sourceKind:'hr-resume-reject',...signals});
    handleNodeClick('淘汰');
    alert('已标记为简历不通过，并记录为筛选优化样本。');
  };

  const handleMoveToPool = () => {
    setSelectedFolderId('all');
    setShowTransferModal(true);
  };

  const getTalentPoolFolders = () => {
    const saved = localStorage.getItem('talent_pool_folders');
    if (saved) {
      try {
        return JSON.parse(saved);
      } catch (e) {}
    }
    return [
      { id: 'all', name: '全部人才备存库', isSystem: true },
      { id: 'high_match', name: 'AI 高匹配核心人才', isSystem: true },
      { id: 'expert', name: '大厂架构专家储备', isSystem: true },
      { id: 'tech', name: '技术攻坚组 (Java/Go)', isSystem: true },
      { id: 'pm', name: 'C端产品增长经理', isSystem: true }
    ];
  };

  const handleConfirmTransfer = () => {
    const folders = getTalentPoolFolders();
    const targetFolder = folders.find((f: any) => f.id === selectedFolderId);
    const folderName = targetFolder ? targetFolder.name : '全部人才备存库';

    // Call onUpdateCandidate to save the talentPoolFolderId and status archived
    onUpdateCandidate({
      ...candidate,
      status: 'archived',
      talentPoolFolderId: selectedFolderId
    });

    // Also update activeStep node to trigger visual feedback
    setActiveStep('沉淀企业人才库');

    alert(`已顺利将该候选人移入企业人才库：【${folderName}】分类中！`);
    setShowTransferModal(false);
  };

  // Standard Resume mock components
  const parsedEdu = parseEducation(candidate.education || '');
  const schoolName = parsedEdu[0] || '示例院校01';
  const degreeVal = parsedEdu[1] || '硕士';

  // Computed / fallback mock risk & duplicate data
  const candidateDupRate = candidate.duplicateRate ?? (candidate.dedupStatus === 'suspected' ? 78 : (candidate.dedupStatus === 'merged' ? 100 : 12));
  const dupLevel = candidateDupRate <= 30 ? 'low' : candidateDupRate <= 70 ? 'medium' : 'high';

  // Helper to dynamically compile associated positions for a candidate
  const getCandidateRelations = (cand: Candidate) => {
    if (cand.positionRelations && cand.positionRelations.length > 0) {
      return cand.positionRelations;
    }
    const relations = [];
    const primaryPos = allPositions?.find((p: any) => p.title === cand.position || p.id === cand.position);
    relations.push({
      positionId: primaryPos?.id || 'pos_default',
      positionTitle: cand.position || '核心技术研发岗',
      department: primaryPos?.department || '研发中心',
      location: primaryPos?.location || cand.city || '北京/总部',
      aiScore: cand.matchScore || 75,
      matchRate: cand.matchScore || 75,
      stageStatus: cand.status === 'resume_review' ? '待筛选' : cand.status === 'interview' ? '已约面' : cand.status === 'offer' ? 'Offer' : cand.status === 'onboarded' ? 'Offer' : '已淘汰',
      owner: '演示成员01',
      updatedTime: cand.updateTime?.split(' ')[0] || '2026-06-29'
    });

    // Seed mock data for richer display
    if (cand.name === '样例07' || cand.id === 'cand_sample10' || cand.name.includes('群')) {
      relations.push({
        positionId: 'pos_other_1',
        positionTitle: 'AI算法研究院专家',
        department: '卓越研发中心',
        location: '上海',
        aiScore: 76,
        matchRate: 76,
        stageStatus: '待考量',
        owner: '演示成员01',
        updatedTime: '2026-06-29'
      });
      relations.push({
        positionId: 'pos_other_2',
        positionTitle: '资深前端开发工程师',
        department: 'HR SaaS终端研发中心',
        location: '上海',
        aiScore: 88,
        matchRate: 85,
        stageStatus: '推荐面试',
        owner: '演示成员03',
        updatedTime: '2026-06-28'
      });
    } else if (cand.id === 'cand_sample01' || cand.name === '样例01') {
      relations.push({
        positionId: 'pos_other_3',
        positionTitle: '高级产品经理 (千万级日活方向)',
        department: 'HR SaaS产品中心',
        location: '北京',
        aiScore: 82,
        matchRate: 82,
        stageStatus: '待筛选',
        owner: '演示成员02',
        updatedTime: '2026-06-29'
      });
      relations.push({
        positionId: 'pos_other_4',
        positionTitle: '技术负责人 (架构方向)',
        department: '核心架构演进部',
        location: '北京',
        aiScore: 88,
        matchRate: 88,
        stageStatus: '推荐面试',
        owner: '演示成员01',
        updatedTime: '2026-06-28'
      });
    } else if (cand.name.includes('张') || cand.name.includes('李') || cand.name.includes('赵')) {
      relations.push({
        positionId: 'pos_other_5',
        positionTitle: '资深大数据架构师',
        department: '架构演进小组',
        location: '北京/总部',
        aiScore: 79,
        matchRate: 79,
        stageStatus: '待初筛',
        owner: '演示成员01',
        updatedTime: '2026-06-27'
      });
    }

    return relations;
  };

  // Flags for module visibility in right column
  const hasModule1Content = (candidate.parseStatus === 'success') || (candidate.certificates && candidate.certificates.length > 0) || candidate.id === 'cand_sample10' || candidate.id === 'cand_sample01';
  const hasModule3Content = !!candidate.reviewerNotes || !!candidate.aiEvaluation || candidate.name === '样例07' || candidate.id === 'cand_sample10' || candidate.id === 'cand_sample01';
  const relationsListForSidebar = getCandidateRelations(candidate);
  const hasModule4Content = relationsListForSidebar && relationsListForSidebar.length > 1;

  return (
    <div className="space-y-6 animate-fade-in select-none">

      {/* 1. TOP HEADER NAVIGATION BAR */}
      <div className="flex items-center justify-between bg-white border border-gray-150 px-5 py-3 rounded-2xl shadow-xs">
        <button
          onClick={onClose}
          className="flex items-center space-x-2 text-gray-500 hover:text-black font-bold text-xs cursor-pointer group"
        >
          <ArrowLeft className="h-4 w-4 group-hover:-translate-x-0.5 transition-transform" />
          <span>返回列表</span>
        </button>

        <div className="flex items-center space-x-2">
          <button
            type="button"
            onClick={() => document.getElementById('candidate-evaluation-center')?.scrollIntoView({ behavior: 'smooth', block: 'start' })}
            className="inline-flex items-center gap-1.5 rounded-xl border border-violet-200 bg-violet-50 px-3.5 py-2 text-xs font-black text-violet-700 transition hover:bg-violet-100"
          >
            <Sparkles className="h-3.5 w-3.5" />
            面试评价
            {candidateInterviewRecords.length > 0 && <span className="rounded-full bg-white px-1.5 py-0.5 text-xs">{candidateInterviewRecords.length}</span>}
          </button>
          {!isBusinessView && (<>
            <button
              onClick={handleAdvanceProcess}
              className="bg-black hover:bg-neutral-800 text-white font-bold text-xs px-3.5 py-2 rounded-xl cursor-pointer shadow-xs transition-all active:scale-98"
            >推进到下一阶段</button>
            <button onClick={handleMarkSuitable} className="bg-emerald-50 text-emerald-700 hover:bg-emerald-100/80 font-bold text-xs px-3.5 py-2 rounded-xl cursor-pointer transition-all">简历筛选通过</button>
            <button onClick={handleMarkUnsuitable} className="bg-rose-50 text-rose-700 hover:bg-rose-100/80 font-bold text-xs px-3.5 py-2 rounded-xl cursor-pointer transition-all">简历不通过</button>
          </>)}
          {isBusinessView && <span className="rounded-xl border border-blue-100 bg-blue-50 px-3 py-2 text-xs font-bold text-blue-700">业务部门只读简历视角</span>}
        </div>
      </div>

      {/* 2. TOP CANDIDATE HIGH-FIDELITY SUMMARY BAR */}
      <div className="bg-white border border-gray-150 rounded-2xl p-5 shadow-xs grid grid-cols-1 md:grid-cols-12 items-center gap-6">

        {/* Profile Card */}
        <div className="md:col-span-4 flex items-center space-x-4">
          <span className="h-12 w-12 bg-blue-600 text-white rounded-full flex items-center justify-center font-black text-lg shadow-sm">
            {candidate.avatar}
          </span>
          <div className="space-y-1">
            <div className="flex items-center space-x-2">
              <h2 className="text-base font-bold text-gray-950 tracking-tight">{candidate.name}</h2>
              <span className={`px-2 py-0.5 rounded text-[8.5px] font-bold border ${
                candidate.channel === '世纪云猎' ? 'bg-blue-50 text-blue-700 border-blue-100' : 'bg-gray-50 text-gray-600 border-gray-200'
              }`}>
                {candidate.channel}
              </span>
            </div>
            <p className="text-xs text-gray-400 font-medium">
              申请职位：<span className="text-gray-900 font-bold">{candidate.position}</span>
            </p>
            <div className="flex items-center space-x-2 text-xs text-gray-400 font-bold mt-1">
              <span className="bg-gray-50 border border-gray-150 px-1.5 py-0.5 rounded">{maskPhone(candidate.phone)}</span>
              <span className="bg-gray-50 border border-gray-150 px-1.5 py-0.5 rounded">{maskEmail(candidate.email)}</span>
            </div>
          </div>
        </div>

        {/* Dynamic Metric Badges Grid */}
        <div className="md:col-span-8 grid grid-cols-2 lg:grid-cols-5 gap-3.5 text-center md:text-left">

          {/* Match Score */}
          <div className="bg-blue-50/25 border border-blue-150 p-2.5 rounded-xl shadow-3xs">
            <span className="text-xs text-blue-500 font-bold block">岗位匹配度</span>
            <span className="text-sm font-black text-blue-700 block mt-0.5">{candidate.matchScore}%</span>
          </div>

          {/* AI Score & Interview Score (Clickable) */}
          <div
            onClick={() => setIsAiModalOpen(true)}
            className="bg-white border border-gray-200 hover:border-blue-500 hover:shadow-xs p-2.5 rounded-xl cursor-pointer transition-all active:scale-98 relative group"
            title="点击查看 AI 评分与面试评价得分拆解"
          >
            <div className="flex justify-between items-start">
              <span className="text-xs text-gray-400 font-bold block">AI 简历评分 & 面试评分</span>
              <span className="h-2 w-2 rounded-full bg-blue-500 animate-pulse" />
            </div>
            <div className="flex items-baseline gap-1 mt-0.5">
              <span className="text-sm font-black text-gray-950 group-hover:text-blue-600">{candidate.aiResumeScore || candidate.matchScore}分</span>
              <span className="text-xs text-purple-700 font-extrabold bg-purple-50 px-1 py-0.2 rounded border border-purple-100">
                面评: {latestCandidateInterviewEvaluation?.aiScore != null ? `${latestCandidateInterviewEvaluation.aiScore}分` : '暂无'}
              </span>
            </div>
            <span className="text-xs text-blue-600 font-bold mt-0.5 block opacity-0 group-hover:opacity-100 transition-opacity">点击查看释义 →</span>
          </div>

          {/* Duplicate Rate (Clickable) */}
          <div
            onClick={() => setIsDupDrawerOpen(true)}
            className={`p-2.5 rounded-xl border cursor-pointer transition-all active:scale-98 hover:shadow-xs group ${
              dupLevel === 'low' ? 'bg-white border-gray-200 hover:border-emerald-500 text-emerald-700' :
              dupLevel === 'medium' ? 'bg-white border-gray-200 hover:border-amber-500 text-amber-700' :
              'bg-white border-gray-200 hover:border-rose-500 text-rose-700'
            }`}
            title="点击查看全局查重与候选人合并建议"
          >
            <div className="flex justify-between items-start">
              <span className="text-xs text-gray-400 font-bold block">查重状态</span>
              <span className={`h-2 w-2 rounded-full ${
                dupLevel === 'low' ? 'bg-emerald-500' : dupLevel === 'medium' ? 'bg-amber-500' : 'bg-rose-500'
              }`} />
            </div>
            <span className="text-sm font-black text-gray-950 block mt-0.5">
              {candidateDupRate}% ({dupLevel === 'low' ? '低重复' : dupLevel === 'medium' ? '疑似重复' : '高重复'})
            </span>
            <span className="text-xs text-blue-600 font-bold mt-0.5 block opacity-0 group-hover:opacity-100 transition-opacity">点击处理查重 →</span>
          </div>

          {/* AI Recommendation Conclusion */}
          <div className="bg-emerald-50/20 border border-emerald-100/30 p-2.5 rounded-xl">
            <span className="text-xs text-emerald-600 font-bold block">AI 推荐结论</span>
            <span className="text-xs font-bold text-emerald-700 block mt-1">推荐面试</span>
          </div>

          {/* Risk Level */}
          <div className="bg-amber-50/20 border border-amber-100/30 p-2.5 rounded-xl">
            <span className="text-xs text-amber-600 font-bold block">风险等级</span>
            <span className="text-xs font-bold text-amber-700 block mt-1">中风险</span>
          </div>

        </div>
      </div>

      <section id="candidate-evaluation-overview" className="rounded-2xl border border-gray-150 bg-white p-4 shadow-xs">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <div className="flex items-center gap-2">
              <Sparkles className="h-4 w-4 text-violet-600" />
              <h3 className="text-xs font-black text-gray-950">候选人评价总览</h3>
            </div>
            <p className="mt-1 text-xs text-gray-400">同一档案集中查看 AI 简历评价、每轮面试评价、业务部门反馈与最终综合判断。</p>
          </div>
          <button type="button" onClick={() => document.getElementById('candidate-evaluation-center')?.scrollIntoView({ behavior: 'smooth', block: 'start' })} className="rounded-xl bg-violet-600 px-3 py-2 text-xs font-bold text-white">查看完整面试评价</button>
        </div>
        <div className="mt-4 grid gap-3 md:grid-cols-2 xl:grid-cols-4">
          <button type="button" onClick={() => setIsAiModalOpen(true)} className="rounded-2xl border border-blue-100 bg-blue-50/40 p-3 text-left transition hover:border-blue-300">
            <div className="flex items-center justify-between"><span className="text-xs font-black text-blue-700">AI 简历评价</span><span className="text-lg font-black text-blue-700">{candidate.aiResumeScore || candidate.matchScore}</span></div>
            <p className="mt-2 line-clamp-3 text-xs leading-5 text-gray-600">{candidate.aiSummary || candidate.aiEvaluation?.recommendationReasons?.[0] || 'AI 已根据岗位要求、工作经历与项目证据形成简历匹配判断。'}</p>
          </button>
          <button type="button" onClick={() => document.getElementById('candidate-evaluation-center')?.scrollIntoView({ behavior: 'smooth', block: 'start' })} className="rounded-2xl border border-violet-100 bg-violet-50/40 p-3 text-left transition hover:border-violet-300">
            <div className="flex items-center justify-between"><span className="text-xs font-black text-violet-700">多轮面试评价</span><span className="text-xs font-black text-violet-700">{candidateInterviewRecords.length} 轮</span></div>
            <p className="mt-2 text-xs leading-5 text-gray-600">{latestCandidateInterviewEvaluation?.combinedEvaluation || latestCandidateInterviewEvaluation?.aiEvaluation || (candidateInterviewRecords.length ? '已有面试记录，点击查看每轮 AI 与人工评价。' : '尚未产生面试评价。')}</p>
          </button>
          <div className="rounded-2xl border border-amber-100 bg-amber-50/40 p-3">
            <div className="flex items-center justify-between"><span className="text-xs font-black text-amber-700">业务部门反馈</span><span className={`rounded-full px-2 py-0.5 text-xs font-black ${businessResumeFeedback.decision?.result === 'rejected' ? 'bg-rose-100 text-rose-700' : businessResumeFeedback.evaluation ? 'bg-emerald-100 text-emerald-700' : 'bg-white text-gray-400'}`}>{businessResumeFeedback.decision?.result === 'rejected' ? '建议不通过' : businessResumeFeedback.evaluation ? '已反馈' : '待反馈'}</span></div>
            <p className="mt-2 line-clamp-3 text-xs leading-5 text-gray-600">{businessResumeFeedback.evaluation || businessResumeFeedback.decision?.note || '业务部门尚未提交简历或面试反馈。'}</p>
          </div>
          <div className={`rounded-2xl border p-3 ${candidateInterviewRecords.some(r => { const e = interviewEvaluationFor(r); return e?.humanConfirmed && e.humanResult === 'rejected'; }) ? 'border-rose-100 bg-rose-50/40' : candidateInterviewRecords.filter(r => interviewEvaluationFor(r)?.humanConfirmed).length >= 2 ? 'border-emerald-100 bg-emerald-50/40' : 'border-slate-200 bg-slate-50/60'}`}>
            <div className="flex items-center justify-between"><span className="text-xs font-black text-gray-700">综合面试结论</span><ShieldCheck className="h-4 w-4 text-gray-400" /></div>
            <p className="mt-2 text-xs font-black text-gray-900">{candidateInterviewRecords.some(r => { const e = interviewEvaluationFor(r); return e?.humanConfirmed && e.humanResult === 'rejected'; }) ? '不通过' : candidateInterviewRecords.filter(r => interviewEvaluationFor(r)?.humanConfirmed).length >= 2 ? '建议通过' : '待人工确认'}</p>
            <p className="mt-1 text-xs leading-5 text-gray-500">人工面试官具有决策优先权；AI 只融合全部证据形成辅助综合评价。</p>
          </div>
        </div>
      </section>

      {!isBusinessView && (businessResumeFeedback.evaluation || businessResumeFeedback.decision) && (
        <section className="rounded-2xl border border-amber-200 bg-amber-50/40 p-4 shadow-xs">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <h3 className="text-xs font-black text-gray-950">业务部门简历反馈</h3>
              <p className="mt-1 text-xs text-gray-500">业务部门保存简历评价或标记简历不通过后实时同步到 HR 候选人档案；HR保留最终归档权限。</p>
            </div>
            {businessResumeFeedback.decision?.result === 'rejected' && <span className="rounded-full border border-rose-200 bg-rose-50 px-2.5 py-1 text-xs font-black text-rose-700">业务建议：简历不通过</span>}
          </div>
          {businessResumeFeedback.evaluation && <div className="mt-3 rounded-xl border border-white/80 bg-white p-3 text-xs leading-5 text-gray-700"><b>业务简历评价：</b>{businessResumeFeedback.evaluation}</div>}
          {businessResumeFeedback.decision?.note && <div className="mt-2 rounded-xl border border-rose-100 bg-rose-50/70 p-3 text-xs leading-5 text-rose-800"><b>不通过原因：</b>{businessResumeFeedback.decision.note}</div>}
        </section>
      )}

      {/* 面试流程由右侧招聘流程与“面试反馈与综合评价”统一承载，避免重复展示。 */}

      {/* 3. TWO PANEL CORE SCREEN */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-6 items-start">

        {/* LEFT COMPARTMENT: STANDARD RESUME TEMPLATE (span 7) */}
        <div className="lg:col-span-7 space-y-6 flex flex-col">

          {/* Main Resume Document Card */}
          <div className="bg-white border border-gray-150 rounded-2xl shadow-xs overflow-hidden flex flex-col">

          {/* Header Bar */}
          <div className="bg-gray-50 px-5 border-b border-gray-150 py-3.5 flex items-center justify-between shrink-0">
            <div className="flex items-center space-x-2 text-xs font-bold text-gray-700">
              {candidate.parseStatus === 'success' ? (
                <>
                  <span className="bg-emerald-50 text-emerald-700 border border-emerald-200 px-2.5 py-0.5 rounded-full text-xs font-black flex items-center gap-1">
                    <Sparkles className="h-3 w-3 text-emerald-600 animate-pulse" />
                    AI 智能解析模板
                  </span>
                  <span className="bg-blue-50 text-blue-700 border border-blue-200 px-2.5 py-0.5 rounded-full text-xs font-black">
                    原始投递简历已对齐
                  </span>
                </>
              ) : (
                <span className="bg-amber-50 text-amber-700 border border-amber-200 px-2.5 py-0.5 rounded-full text-xs font-black flex items-center gap-1">
                  <AlertTriangle className="h-3 w-3 text-amber-600" />
                  原始简历 (未启用/暂无AI解析模板)
                </span>
              )}
            </div>

            <div className="flex items-center space-x-2 text-xs font-bold text-gray-500">
              <span className="bg-emerald-50 text-emerald-700 px-2 py-0.5 rounded border border-emerald-100 text-xs">
                {candidate.parseStatus === 'success' ? 'AI 自动回填 100%' : '未回填'}
              </span>
              <button
                onClick={() => alert(`正在导出 ${candidate.name} 的公司标准简历.pdf ...`)}
                className="hover:text-black flex items-center gap-0.5 transition-colors cursor-pointer"
              >
                <Download className="h-3.5 w-3.5" />
                <span>导出标准PDF</span>
              </button>
            </div>
          </div>

          {/* STANDARD RESUME DOCUMENT WORKSPACE */}
          <div className="p-6 bg-gray-100/35 max-h-[1200px] overflow-y-auto leading-relaxed flex-1">
            <div className="bg-white border border-gray-200 rounded-2xl p-8 shadow-sm space-y-6 mx-auto max-w-[620px] text-gray-700 text-xs">

              {candidate.parseStatus === 'success' ? (
                <>
                  {/* Dynamic Header */}
                  <div className="border-b-2 border-gray-950 pb-5 text-center space-y-1.5">
                    <h1 className="text-base font-black text-gray-950 tracking-tight">
                      世纪云猎合作伙伴 • 候选人 AI 智能解析主档案
                    </h1>
                    <p className="text-[10.5px] text-gray-400 font-bold font-mono">
                      主档案编号: ATS-{candidate.id.toUpperCase()} | 智筛对齐精度: 高 | 更新日期: 2026-06-29
                    </p>
                  </div>

                  {activeResumeTemplate && (
                    <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-blue-100 bg-blue-50/60 px-4 py-3">
                      <div>
                        <p className="text-xs font-bold text-blue-500">当前岗位简历模板</p>
                        <p className="mt-0.5 text-[12px] font-black text-slate-900">{activeResumeTemplate.name}</p>
                      </div>
                      <div className="flex max-w-[360px] flex-wrap justify-end gap-1.5">
                        {activeResumeTemplate.sections.map(section => (
                          <span key={section} className="rounded-md bg-white px-2 py-1 text-xs font-bold text-slate-600 ring-1 ring-blue-100">{section}</span>
                        ))}
                      </div>
                    </div>
                  )}

                  {/* 一、基本信息 */}
                  <div className={`${resumeSectionEnabled('基本信息') ? '' : 'hidden'} space-y-3 pb-6 border-b border-gray-150`}>
                    <h2 className="text-[13px] font-black text-gray-950 uppercase tracking-wider border-l-4 border-blue-600 pl-2.5 flex items-center justify-between">
                      <span>一、基本信息 / Personal Profile</span>
                      <span className="text-xs bg-emerald-50 text-emerald-700 border border-emerald-200 px-1.5 py-0.5 rounded font-black">
                        当前状态：{candidate.globalStatus || '可联系'}
                      </span>
                    </h2>
                    <div className="grid grid-cols-2 sm:grid-cols-3 gap-y-3 gap-x-6 text-xs text-gray-600 font-semibold">
                      <div>姓名：<strong className="text-gray-950 font-bold">{highlightText(candidate.name)}</strong></div>
                      <div>性别：<strong className="text-gray-950 font-bold">{candidate.gender || '男'}</strong></div>
                      <div>出生年份：<strong className="text-gray-950 font-bold">{candidate.age ? `${2026 - candidate.age}年` : '1997年'}</strong></div>
                      <div>手机号码：<strong className="text-gray-950 font-bold">{candidate.phone}</strong></div>
                      <div>电子邮箱：<strong className="text-gray-950 font-bold">{candidate.email}</strong></div>
                      <div>当前所在城市：<strong className="text-gray-950 font-bold">{highlightText(candidate.city || '北京')}</strong></div>
                      <div>期望工作城市：<strong className="text-gray-950 font-bold">{highlightText(candidate.expectedCity?.join('、') || candidate.city || '北京')}</strong></div>
                      <div>工作年限：<strong className="text-gray-950 font-bold">{candidate.workYears || 4} 年</strong></div>
                      <div>最高学历：<strong className="text-gray-950 font-bold">{highlightText(degreeVal)}</strong></div>
                      <div>当前公司：<strong className="text-gray-950 font-bold">{highlightText(candidate.lastCompany || '自由职业')}</strong></div>
                      <div>当前职位：<strong className="text-gray-950 font-bold">{highlightText(candidate.currentPosition || '核心后端研发骨干')}</strong></div>
                      <div>当前薪资：<strong className="text-gray-950 font-bold">{candidate.expectedSalaryMin ? `${Math.round(candidate.expectedSalaryMin * 0.8)}K` : '20K'}</strong></div>
                      <div>期望薪资：<strong className="text-gray-950 font-bold">{candidate.expectedSalaryMin ? `${candidate.expectedSalaryMin}K - ${candidate.expectedSalaryMax}K` : '25K - 35K'}</strong></div>
                    </div>

                    <div className="pt-2 text-xs text-gray-500 font-semibold space-y-2">
                      <div>
                        <span className="text-gray-400">当前求职状态：</span>
                        <div className="flex flex-wrap gap-1.5 mt-1">
                          {['在职正在找工作', '在职看看机会', '离职正在找工作', '暂无跳槽打算'].map((st) => {
                            const isSelected = (candidate.jobSeekingStatus?.includes('在职') && candidate.jobSeekingStatus?.includes('积极') && st === '在职正在找工作') ||
                                               (candidate.jobSeekingStatus?.includes('在职') && (candidate.jobSeekingStatus?.includes('考虑') || candidate.jobSeekingStatus?.includes('看看')) && st === '在职看看机会') ||
                                               (candidate.jobSeekingStatus?.includes('离职') && st === '离职正在找工作') ||
                                               (candidate.jobSeekingStatus?.includes('暂不') && st === '暂无跳槽打算') ||
                                               (!candidate.jobSeekingStatus && st === '在职看看机会');
                            return (
                              <span key={st} className={`px-2 py-0.5 rounded text-xs font-bold border transition-all ${
                                isSelected ? 'bg-emerald-50 text-emerald-700 border-emerald-250 font-extrabold' : 'bg-gray-50 text-gray-400 border-gray-150 opacity-60'
                              }`}>
                                {st === '在职看看机会' && isSelected ? '✓ 在职看看机会' : st}
                              </span>
                            );
                          })}
                        </div>
                      </div>
                      <div className="pt-1">
                        <span className="text-gray-400">最快到岗时间：</span>
                        <div className="flex flex-wrap gap-1.5 mt-1">
                          {['立即到岗', '1周内', '2周内', '1个月内', '需协商'].map((av) => {
                            const isSelected = (candidate.availability === av) || (!candidate.availability && av === '2周内');
                            return (
                              <span key={av} className={`px-2 py-0.5 rounded text-xs font-bold border transition-all ${
                                isSelected ? 'bg-blue-50 text-blue-700 border-blue-200 font-extrabold' : 'bg-gray-50 text-gray-400 border-gray-150 opacity-60'
                              }`}>
                                {isSelected ? `✓ ${av}` : av}
                              </span>
                            );
                          })}
                        </div>
                      </div>
                    </div>
                  </div>

                  {/* 二、求职意向 */}
                  <div className={`${resumeSectionEnabled('求职意向') ? '' : 'hidden'} space-y-3 pb-6 border-b border-gray-150`}>
                    <h2 className="text-[13px] font-black text-gray-950 uppercase tracking-wider border-l-4 border-blue-600 pl-2.5">
                      二、求职意向 / Employment Intent
                    </h2>
                    <div className="grid grid-cols-2 gap-y-3 text-xs text-gray-600 font-semibold">
                      <div>期望岗位：<strong className="text-gray-950 font-bold">{highlightText(candidate.position)}</strong></div>
                      <div>期望行业：<strong className="text-gray-950">{candidate.aiIndustryTags?.join('、') || '互联网 / SaaS 软件'}</strong></div>
                      <div>期望城市：<strong className="text-gray-950">{highlightText(candidate.expectedCity?.join('、') || candidate.city || '北京')}</strong></div>
                      <div>职业发展方向：<strong className="text-gray-950">{candidate.positionLevel || '资深技术专家 / 架构师'}</strong></div>
                    </div>

                    <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 pt-2 text-[10.5px] text-gray-500 font-semibold">
                      <div>
                        <span className="text-gray-400 block mb-1">期望工作类型：</span>
                        <div className="flex gap-1">
                          {['全职', '兼职', '实习', '外包', '远程'].map(t => (
                            <span key={t} className={`px-1.5 py-0.5 rounded text-xs border ${t === '全职' ? 'bg-blue-50 text-blue-700 border-blue-100 font-bold' : 'text-gray-300 border-gray-100'}`}>{t}</span>
                          ))}
                        </div>
                      </div>
                      <div>
                        <span className="text-gray-400 block mb-1">是否接受出差：</span>
                        <div className="flex gap-1">
                          {['是', '否', '可协商'].map(t => (
                            <span key={t} className={`px-1.5 py-0.5 rounded text-xs border ${t === '可协商' ? 'bg-blue-50 text-blue-700 border-blue-100 font-bold' : 'text-gray-300 border-gray-100'}`}>{t}</span>
                          ))}
                        </div>
                      </div>
                      <div>
                        <span className="text-gray-400 block mb-1">是否接受调岗：</span>
                        <div className="flex gap-1">
                          {['是', '否', '可协商'].map(t => (
                            <span key={t} className={`px-1.5 py-0.5 rounded text-xs border ${t === '可协商' ? 'bg-blue-50 text-blue-700 border-blue-100 font-bold' : 'text-gray-300 border-gray-100'}`}>{t}</span>
                          ))}
                        </div>
                      </div>
                    </div>

                    <div className="pt-1.5 text-[10.5px] text-gray-500 font-semibold">
                      <span className="text-gray-400 block mb-1">期望公司类型：</span>
                      <div className="flex flex-wrap gap-1">
                        {['互联网', 'SaaS', '金融', '制造', '教育', '医疗', '其他'].map(t => {
                          const isSelected = t === '互联网' || t === 'SaaS';
                          return (
                            <span key={t} className={`px-1.5 py-0.5 rounded text-xs border ${isSelected ? 'bg-blue-50 text-blue-700 border-blue-100 font-bold' : 'text-gray-300 border-gray-100'}`}>{t}</span>
                          );
                        })}
                      </div>
                    </div>
                  </div>

                  {/* 三、教育经历 */}
                  <div className={`${resumeSectionEnabled('教育经历') ? '' : 'hidden'} space-y-3 pb-6 border-b border-gray-150`}>
                    <h2 className="text-[13px] font-black text-gray-950 uppercase tracking-wider border-l-4 border-blue-600 pl-2.5">
                      三、教育经历 / Education Background
                    </h2>

                    {candidate.educationHistory && candidate.educationHistory.length > 0 ? (
                      candidate.educationHistory.map((edu, idx) => (
                        <div key={idx} className="space-y-2 border-b border-gray-50 pb-3 last:border-0 last:pb-0">
                          <div className="text-xs font-bold text-blue-600">教育经历 {idx + 1}</div>
                          <div className="grid grid-cols-2 gap-y-1.5 text-xs text-gray-600 font-semibold">
                            <div>学校名称：<strong className="text-gray-950">{highlightText(edu.school)}</strong></div>
                            <div>专业名称：<strong className="text-gray-950">{highlightText(edu.major)}</strong></div>
                            <div>入学时间：<strong className="text-gray-950">{edu.period.split(' - ')[0] || '2019.09'}</strong></div>
                            <div>毕业时间：<strong className="text-gray-950">{edu.period.split(' - ')[1] || '2022.06'}</strong></div>
                          </div>
                          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 pt-1 text-[10.5px] text-gray-500 font-semibold">
                            <div className="flex items-center gap-1.5">
                              <span>学历层次：</span>
                              <div className="flex gap-1">
                                {['高中', '大专', '本科', '硕士', 'MBA', 'EMBA', '博士'].map(d => {
                                  const isMatch = edu.degree?.includes(d) || d === edu.degree;
                                  return (
                                    <span key={d} className={`px-1 rounded text-[8.5px] border ${isMatch ? 'bg-emerald-50 text-emerald-700 border-emerald-250 font-bold' : 'text-gray-300 border-gray-100'}`}>{d}</span>
                                  );
                                })}
                              </div>
                            </div>
                            <div className="flex items-center gap-1.5">
                              <span>是否统招：</span>
                              <span className="bg-emerald-50 text-emerald-700 border border-emerald-200 px-1.5 py-0.2 rounded text-xs font-bold">是</span>
                            </div>
                          </div>
                          <div className="text-[10.5px] text-gray-500 font-semibold pt-1">
                            <span className="text-gray-400">院校标签：</span>
                            <div className="flex gap-1.5 mt-1">
                              {['985', '211', '双一流', '海外院校', '普通院校'].map(lbl => {
                                const isSelected = (edu.school?.includes('北京') || edu.school?.includes('清华') || edu.school?.includes('航空') || edu.school?.includes('浙江')) && (lbl === '985' || lbl === '211' || lbl === '双一流');
                                return (
                                  <span key={lbl} className={`px-1.5 py-0.5 rounded text-xs border ${isSelected ? 'bg-blue-50 text-blue-700 border-blue-150 font-bold' : 'text-gray-100 text-gray-300 border-transparent opacity-50'}`}>{lbl}</span>
                                );
                              })}
                            </div>
                          </div>
                          <div className="text-[10.5px] text-gray-500 font-semibold">
                            <span className="text-gray-400">主修课程：</span>
                            <span className="text-gray-700">高级软件架构、分布式计算原理、大数据挖掘、容器云底座技术与Kubernetes等核心计算机专业课程。</span>
                          </div>
                          <div className="text-[10.5px] text-gray-500 font-semibold">
                            <span className="text-gray-400">在校经历 / 荣誉奖项：</span>
                            <span className="text-gray-700">多次获得一等学业奖学金，校级优秀研究生干部，在分布式治理团队担任小组长。</span>
                          </div>
                        </div>
                      ))
                    ) : (
                      <div className="space-y-2">
                        <div className="text-xs font-bold text-blue-600">教育经历 1</div>
                        <div className="grid grid-cols-2 gap-y-1.5 text-xs text-gray-600 font-semibold">
                          <div>学校名称：<strong className="text-gray-950">{highlightText(schoolName)}</strong></div>
                          <div>专业名称：<strong className="text-gray-950">{highlightText(candidate.major || '计算机科学与技术')}</strong></div>
                          <div>入学时间：<strong className="text-gray-950">2019.09</strong></div>
                          <div>毕业时间：<strong className="text-gray-950">2022.06</strong></div>
                        </div>
                        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 pt-1 text-[10.5px] text-gray-500 font-semibold">
                          <div className="flex items-center gap-1.5">
                            <span>学历层次：</span>
                            <div className="flex gap-1">
                              {['高中', '大专', '本科', '硕士', 'MBA', 'EMBA', '博士'].map(d => {
                                const isMatch = degreeVal?.includes(d) || d === degreeVal;
                                return (
                                  <span key={d} className={`px-1 rounded text-[8.5px] border ${isMatch ? 'bg-emerald-50 text-emerald-700 border-emerald-250 font-bold' : 'text-gray-300 border-gray-100'}`}>{d}</span>
                                );
                              })}
                            </div>
                          </div>
                          <div className="flex items-center gap-1.5">
                            <span>是否统招：</span>
                            <span className="bg-emerald-50 text-emerald-700 border border-emerald-200 px-1.5 py-0.2 rounded text-xs font-bold">是</span>
                          </div>
                        </div>
                        <div className="text-[10.5px] text-gray-500 font-semibold pt-1">
                          <span className="text-gray-400">院校标签：</span>
                          <div className="flex gap-1.5 mt-1">
                            {['985', '211', '双一流', '海外院校', '普通院校'].map(lbl => {
                              const isSelected = (schoolName.includes('北京') || schoolName.includes('清华') || schoolName.includes('航空')) && (lbl === '985' || lbl === '211' || lbl === '双一流');
                              return (
                                <span key={lbl} className={`px-1.5 py-0.5 rounded text-xs border ${isSelected ? 'bg-blue-50 text-blue-700 border-blue-150 font-bold' : 'text-gray-100 text-gray-300 border-transparent opacity-50'}`}>{lbl}</span>
                              );
                            })}
                          </div>
                        </div>
                        <div className="text-[10.5px] text-gray-500 font-semibold">
                          <span className="text-gray-400">主修课程：</span>
                          <span className="text-gray-700">高级软件架构、分布式计算原理、大数据挖掘、容器云底座技术与Kubernetes等核心计算机专业课程。</span>
                        </div>
                        <div className="text-[10.5px] text-gray-500 font-semibold">
                          <span className="text-gray-400">在校经历 / 荣誉奖项：</span>
                          <span className="text-gray-700">在校期间曾发表过分布式容灾缓存算法方向的研究报告，并多次获得一等学业奖学金。</span>
                        </div>
                      </div>
                    )}
                  </div>

                  {/* 四、工作经历 */}
                  <div className={`${resumeSectionEnabled('工作经历') ? '' : 'hidden'} space-y-4 pb-6 border-b border-gray-150`}>
                    <h2 className="text-[13px] font-black text-gray-950 uppercase tracking-wider border-l-4 border-blue-600 pl-2.5">
                      四、工作经历 / Professional Experience
                    </h2>

                    {candidate.workHistory && candidate.workHistory.length > 0 ? (
                      candidate.workHistory.map((work, idx) => (
                        <div key={idx} className="space-y-2 border-b border-gray-100 pb-4 last:border-0 last:pb-0">
                          <div className="text-xs font-bold text-blue-600">工作经历 {idx + 1}</div>
                          <div className="grid grid-cols-2 gap-y-1.5 text-xs text-gray-600 font-semibold">
                            <div>公司名称：<strong className="text-gray-950">{highlightText(work.company)}</strong></div>
                            <div>所属行业：<strong className="text-gray-950">{candidate.aiIndustryTags?.[0] || '互联网科技'}</strong></div>
                            <div>公司规模：<strong className="text-gray-950">100 - 500人</strong></div>
                            <div>任职岗位：<strong className="text-gray-950">{highlightText(work.position)}</strong></div>
                            <div>所属部门：<strong className="text-gray-950">核心研发组</strong></div>
                            <div>汇报对象：<strong className="text-gray-950">技术总监</strong></div>
                            <div>下属人数：<strong className="text-gray-950">3 - 5人</strong></div>
                            <div>工作时间：<strong className="text-gray-950 font-mono">{work.period}</strong></div>
                            <div>离职原因：<strong className="text-gray-950">寻求更大的个人技术发展空间与平台</strong></div>
                          </div>
                          <div className="text-xs text-gray-500 font-semibold leading-relaxed whitespace-pre-wrap mt-1">
                            <span className="text-gray-400 block font-bold">工作职责：</span>
                            <div className="text-gray-700 pl-1 mt-0.5 space-y-0.5">
                              {work.desc ? work.desc.split('\n').map((line, lidx) => (
                                <p key={lidx}>{line}</p>
                              )) : (
                                <>
                                  <p>1. 全面主导核心 SaaS 业务线底层微服务接口的重构与高可用演进，高负载期接口吞吐率提升 40%；</p>
                                  <p>2. 设计并维护多级缓存框架，解决大批量数据高频查询、热点排重校验、雪崩及延迟难题；</p>
                                  <p>3. 编写限流降级及弹性熔断策略，成功应对多次亿级大流量洪峰突袭。</p>
                                </>
                              )}
                            </div>
                          </div>
                          {work.achievements && (
                            <div className="text-xs text-gray-500 font-semibold leading-relaxed mt-1">
                              <span className="text-gray-400 block font-bold">主要业绩：</span>
                              <div className="text-gray-700 pl-1 mt-0.5 space-y-0.5">
                                <p>{highlightText(work.achievements)}</p>
                              </div>
                            </div>
                          )}
                          <div className="text-xs text-gray-500 font-semibold leading-relaxed mt-1 bg-gray-50 p-2 rounded-xl border border-gray-150">
                            <span className="text-gray-400 block font-bold">关键成果数据：</span>
                            <p className="text-gray-800 mt-0.5">
                              负责的核心微服务接口 QPS 吞吐量提升至 12,000+，排重哈希算法拦截效率提升 55%，保障大流量高负载期 99.99% 的系统稳定性。
                            </p>
                          </div>
                        </div>
                      ))
                    ) : (
                      <div className="space-y-4">
                        <div className="space-y-2 border-b border-gray-100 pb-4">
                          <div className="text-xs font-bold text-blue-600">工作经历 1</div>
                          <div className="grid grid-cols-2 gap-y-1.5 text-xs text-gray-600 font-semibold">
                            <div>公司名称：<strong className="text-gray-950">{highlightText(candidate.lastCompany || '知名高并发技术服务中心')}</strong></div>
                            <div>所属行业：<strong className="text-gray-950">互联网/软件/SaaS</strong></div>
                            <div>公司规模：<strong className="text-gray-950">100 - 500人</strong></div>
                            <div>任职岗位：<strong className="text-gray-950">{highlightText(candidate.currentPosition || '核心后端研发骨干')}</strong></div>
                            <div>所属部门：<strong className="text-gray-950">架构演进小组</strong></div>
                            <div>汇报对象：<strong className="text-gray-950">技术负责人</strong></div>
                            <div>下属人数：<strong className="text-gray-950">3人</strong></div>
                            <div>工作时间：<strong className="text-gray-950 font-mono">2023.07 - 至今</strong></div>
                            <div>离职原因：<strong className="text-gray-950">在职寻新平台机会</strong></div>
                          </div>
                          <div className="text-xs text-gray-500 font-semibold leading-relaxed mt-1">
                            <span className="text-gray-400 block font-bold">工作职责：</span>
                            <div className="text-gray-700 pl-1 mt-0.5 space-y-0.5">
                              <p>1. 全面主导核心 SaaS 业务线底层微服务接口的重构与高可用演进，高负载期接口吞吐率提升 40%；</p>
                              <p>2. 设计并维护多级缓存框架，解决大批量数据高频查询、热点排重校验、雪崩及延迟难题；</p>
                              <p>3. 编写限流降级及弹性熔断策略，成功应对多次亿级大流量洪峰突袭。</p>
                            </div>
                          </div>
                          <div className="text-xs text-gray-500 font-semibold leading-relaxed mt-1">
                            <span className="text-gray-400 block font-bold">主要业绩：</span>
                            <div className="text-gray-700 pl-1 mt-0.5 space-y-0.5">
                              <p>完成了整个交易底层网关的数据分桶高可用重构，性能压测下系统单点平均响应时间缩短 35%。</p>
                            </div>
                          </div>
                          <div className="text-xs text-gray-500 font-semibold leading-relaxed mt-1 bg-gray-50 p-2 rounded-xl border border-gray-150">
                            <span className="text-gray-400 block font-bold">关键成果数据：</span>
                            <p className="text-gray-800 mt-0.5">
                              成功将主链路接口吞吐提升至 10,000 QPS 以上，系统崩溃率从万分之五降至零。
                            </p>
                          </div>
                        </div>

                        <div className="space-y-2">
                          <div className="text-xs font-bold text-blue-600">工作经历 2</div>
                          <div className="grid grid-cols-2 gap-y-1.5 text-xs text-gray-600 font-semibold">
                            <div>公司名称：<strong className="text-gray-950">前沿软件开发研究院</strong></div>
                            <div>所属行业：<strong className="text-gray-950">云计算/系统软件</strong></div>
                            <div>公司规模：<strong className="text-gray-950">500 - 1000人</strong></div>
                            <div>任职岗位：<strong className="text-gray-950">中级软件开发工程师</strong></div>
                            <div>所属部门：<strong className="text-gray-950">分布式基础平台研发部</strong></div>
                            <div>汇报对象：<strong className="text-gray-950">技术总监</strong></div>
                            <div>下属人数：<strong className="text-gray-950">0人</strong></div>
                            <div>工作时间：<strong className="text-gray-950 font-mono">2021.07 - 2023.06</strong></div>
                            <div>离职原因：<strong className="text-gray-950">寻求更好的地域发展与架构重塑经历</strong></div>
                          </div>
                          <div className="text-xs text-gray-500 font-semibold leading-relaxed mt-1">
                            <span className="text-gray-400 block font-bold">工作职责：</span>
                            <div className="text-gray-700 pl-1 mt-0.5 space-y-0.5">
                              <p>1. 承担分布式业务系统高并发底层代码库的日常优化与重构设计；</p>
                              <p>2. 参与消息队列多维投递分桶架构的搭建，解决极端大并发下的消息死锁及重投溢出问题。</p>
                            </div>
                          </div>
                          <div className="text-xs text-gray-500 font-semibold leading-relaxed mt-1">
                            <span className="text-gray-400 block font-bold">主要业绩：</span>
                            <div className="text-gray-700 pl-1 mt-0.5 space-y-0.5">
                              <p>设计的高吞吐自适应分片投递框架已被推广至整个基础平台，平稳支持数千次线上演练。</p>
                            </div>
                          </div>
                          <div className="text-xs text-gray-500 font-semibold leading-relaxed mt-1 bg-gray-50 p-2 rounded-xl border border-gray-150">
                            <span className="text-gray-400 block font-bold">关键成果数据：</span>
                            <p className="text-gray-800 mt-0.5">
                              降低核心系统由于队列重投引起的网络流量损耗达 22%，极大提升整体数据一致性表现。
                            </p>
                          </div>
                        </div>
                      </div>
                    )}
                  </div>

                  {/* 五、项目经历 */}
                  <div className={`${resumeSectionEnabled('项目经历') ? '' : 'hidden'} space-y-4 pb-6 border-b border-gray-150`}>
                    <h2 className="text-[13px] font-black text-gray-950 uppercase tracking-wider border-l-4 border-blue-600 pl-2.5">
                      五、项目经历 / Key Projects
                    </h2>

                    {candidate.projectHistory && candidate.projectHistory.length > 0 ? (
                      candidate.projectHistory.map((proj, idx) => (
                        <div key={idx} className="space-y-2 border-b border-gray-100 pb-4 last:border-0 last:pb-0">
                          <div className="text-xs font-bold text-blue-600">项目经历 {idx + 1}</div>
                          <div className="grid grid-cols-2 gap-y-1.5 text-xs text-gray-600 font-semibold">
                            <div>项目名称：<strong className="text-gray-950">{highlightText(proj.name)}</strong></div>
                            <div>项目时间：<strong className="text-gray-950 font-mono">{proj.period}</strong></div>
                            <div>项目背景：<strong className="text-gray-950">高并发高吞吐重构攻坚，解决由于高并发流量带来的系统单点故障及性能瓶颈。</strong></div>
                            <div>项目角色：<strong className="text-gray-950">{highlightText(proj.role)}</strong></div>
                            <div>项目团队规模：<strong className="text-gray-950">12人</strong></div>
                            <div>使用工具/技术/方法：<strong className="text-gray-950 font-mono">{proj.tech || 'Spring Cloud, Redis, Kafka'}</strong></div>
                          </div>

                          <div className="text-xs text-gray-500 font-semibold leading-relaxed mt-1">
                            <span className="text-gray-400 block font-bold">项目职责：</span>
                            <p className="text-gray-700 pl-1 mt-0.5">{highlightText(proj.desc)}</p>
                          </div>
                          <div className="text-xs text-gray-500 font-semibold leading-relaxed mt-1">
                            <span className="text-gray-400 block font-bold">项目成果：</span>
                            <p className="text-gray-700 pl-1 mt-0.5">将平均查重响应时间降至 2.5 毫秒，大并发秒级流量下可用度高达 99.99%。</p>
                          </div>
                          <div className="text-xs text-gray-500 font-semibold leading-relaxed mt-1">
                            <span className="text-gray-400 block font-bold">个人贡献说明：</span>
                            <p className="text-gray-700 pl-1 mt-0.5">作为核心所有者主导整体缓存雪崩熔断降级方案的设计，独立编写了高性能多维排重哈希校验算法的核心代码包。</p>
                          </div>
                        </div>
                      ))
                    ) : (
                      <div className="space-y-4">
                        <div className="space-y-2 border-b border-gray-100 pb-4">
                          <div className="text-xs font-bold text-blue-600">项目经历 1</div>
                          <div className="grid grid-cols-2 gap-y-1.5 text-xs text-gray-600 font-semibold">
                            <div>项目名称：<strong className="text-gray-950">千万级高并发分布式重构治理工程</strong></div>
                            <div>项目时间：<strong className="text-gray-950 font-mono">2024.03 - 2024.11</strong></div>
                            <div>项目背景：<strong className="text-gray-950">由于业务极速增加，系统排重效率极低、接口雪崩频繁，导致核心SaaS业务多次中断。</strong></div>
                            <div>项目角色：<strong className="text-gray-950">核心研发 Owner</strong></div>
                            <div>项目团队规模：<strong className="text-gray-950">12人</strong></div>
                            <div>使用工具/技术/方法：<strong className="text-gray-950 font-mono">Spring Cloud, Redis, Kafka, Docker</strong></div>
                          </div>
                          <div className="text-xs text-gray-500 font-semibold leading-relaxed mt-1">
                            <span className="text-gray-400 block font-bold">项目职责：</span>
                            <p className="text-gray-700 pl-1 mt-0.5">
                              主导底层网关高并发性能的深度调优，编写高性能分布式哈希排重及多级分桶索引系统，实现数据快速匹配和分发。
                            </p>
                          </div>
                          <div className="text-xs text-gray-500 font-semibold leading-relaxed mt-1">
                            <span className="text-gray-400 block font-bold">项目成果：</span>
                            <p className="text-gray-700 pl-1 mt-0.5">
                              平均排重响应时间降至 2.5 毫秒，接口整体可用度提升至 99.99%，完美承载大流量冲击。
                            </p>
                          </div>
                          <div className="text-xs text-gray-500 font-semibold leading-relaxed mt-1">
                            <span className="text-gray-400 block font-bold">个人贡献说明：</span>
                            <p className="text-gray-700 pl-1 mt-0.5">
                              提出并设计了全套分布式哈希数据去重引擎架构，解决了集群高吞吐高延迟的硬性痛点问题。
                            </p>
                          </div>
                        </div>

                        <div className="space-y-2">
                          <div className="text-xs font-bold text-blue-600">项目经历 2</div>
                          <div className="grid grid-cols-2 gap-y-1.5 text-xs text-gray-600 font-semibold">
                            <div>项目名称：<strong className="text-gray-950">分布式消息分片高吞吐通道系统</strong></div>
                            <div>项目时间：<strong className="text-gray-950 font-mono">2023.01 - 2023.06</strong></div>
                            <div>项目背景：<strong className="text-gray-950">三方渠道上千个并发接入点的网络高负载期存在极高重试失败率 and 通道拥堵隐患。</strong></div>
                            <div>项目角色：<strong className="text-gray-950">高级研发工程师</strong></div>
                            <div>项目团队规模：<strong className="text-gray-950">8人</strong></div>
                            <div>使用工具/技术/方法：<strong className="text-gray-950 font-mono">Kafka, Go, Etcd, Kubernetes</strong></div>
                          </div>
                          <div className="text-xs text-gray-500 font-semibold leading-relaxed mt-1">
                            <span className="text-gray-400 block font-bold">项目职责：</span>
                            <p className="text-gray-700 pl-1 mt-0.5">
                              负责重构投递消费的自适应分片与死锁防范逻辑，设计轻量级探针用以主动侦测消费热点偏移并主动调整通道承载阀值。
                            </p>
                          </div>
                          <div className="text-xs text-gray-500 font-semibold leading-relaxed mt-1">
                            <span className="text-gray-400 block font-bold">项目成果：</span>
                            <p className="text-gray-700 pl-1 mt-0.5">
                              整体网络吞吐及流速提高 25%，并彻底规避了高负载状态下的跨节点死锁崩溃事故。
                            </p>
                          </div>
                          <div className="text-xs text-gray-500 font-semibold leading-relaxed mt-1">
                            <span className="text-gray-400 block font-bold">个人贡献说明：</span>
                            <p className="text-gray-700 pl-1 mt-0.5">
                              全程负责消息分配机制中探针自适应算法部分的调优与最终联调部署。
                            </p>
                          </div>
                        </div>
                      </div>
                    )}
                  </div>

                  {/* 六、专业技能 */}
                  <div className={`${resumeSectionEnabled('技能/证书') ? '' : 'hidden'} space-y-3 pb-6 border-b border-gray-150`}>
                    <h2 className="text-[13px] font-black text-gray-950 uppercase tracking-wider border-l-4 border-blue-600 pl-2.5">
                      六、专业技能 / Professional Skills
                    </h2>

                    <div className="text-xs text-gray-500 font-semibold space-y-2">
                      <div>
                        <span className="text-gray-400 block mb-1">专业技能：</span>
                        <div className="flex flex-wrap gap-1.5">
                          {(candidate.skills && candidate.skills.length > 0 ? candidate.skills : ['Java', 'Go', 'Redis', 'Spring Cloud', 'Kafka', '分布式架构', '查重算法', '高吞吐调优']).map((skill, index) => {
                            const isMatched = searchKeywords && searchKeywords.length > 0 && searchKeywords.some(kw => skill.toLowerCase().includes(kw.toLowerCase()));
                            return (
                              <span
                                key={index}
                                className={`px-2 py-0.5 rounded text-xs font-bold border transition-all ${
                                  isMatched
                                    ? 'bg-blue-50 text-blue-700 border-blue-200 shadow-3xs font-black'
                                    : 'bg-gray-100 text-gray-700 border-transparent'
                                }`}
                              >
                                {highlightText(skill)}
                              </span>
                            );
                          })}
                        </div>
                      </div>

                      <div>
                        <span className="text-gray-400 block mb-1">工具能力：</span>
                        <div className="flex flex-wrap gap-1">
                          {['Git', 'Docker', 'Kubernetes', 'Jenkins', 'Linux', 'Maven', 'Etcd', 'Prometheus', 'Grafana'].map(tool => (
                            <span key={tool} className="px-1.5 py-0.5 rounded bg-gray-50 border border-gray-200 text-gray-600 text-xs font-bold">{tool}</span>
                          ))}
                        </div>
                      </div>

                      <div className="grid grid-cols-1 sm:grid-cols-3 gap-2 pt-1">
                        <div className="bg-gray-50/50 p-2 rounded-xl border border-gray-150">
                          <span className="text-gray-400 block">1. 普通话：</span>
                          <span className="text-gray-900 font-bold font-sans">流利 (母语级)</span>
                        </div>
                        <div className="bg-gray-50/50 p-2 rounded-xl border border-gray-150">
                          <span className="text-gray-400 block">2. 英语：</span>
                          <span className="text-gray-900 font-bold font-sans">CET-6 (熟练读写)</span>
                        </div>
                        <div className="bg-gray-50/50 p-2 rounded-xl border border-gray-150">
                          <span className="text-gray-400 block">3. 其他语言：</span>
                          <span className="text-gray-500 font-bold font-sans">无</span>
                        </div>
                      </div>

                      <div className="p-3 bg-gray-50/40 border border-gray-150 rounded-xl space-y-1.5">
                        <span className="text-gray-400 block font-bold">管理能力：</span>
                        <div className="flex flex-wrap gap-x-4 gap-y-1">
                          <div className="text-gray-700">1. 是否有团队管理经验：<strong className="text-emerald-700 font-black">{candidate.hasManagementExperience ? '是' : '是 (项目管理)'}</strong></div>
                          <div className="text-gray-700">2. 管理团队规模：<strong className="text-gray-900">5人以内</strong></div>
                        </div>
                        <div className="flex items-center gap-1">
                          <span className="text-gray-400 shrink-0">3. 管理类型：</span>
                          <div className="flex gap-1 flex-wrap">
                            {['项目管理', '团队管理', '跨部门协作', '业务管理'].map(m => {
                              const isSel = m === '项目管理' || m === '跨部门协作';
                              return (
                                <span key={m} className={`px-1.5 py-0.2 rounded text-xs border ${isSel ? 'bg-blue-50 text-blue-700 border-blue-150 font-bold' : 'text-gray-300 border-gray-100'}`}>{m}</span>
                              );
                            })}
                          </div>
                        </div>
                      </div>

                      <div>
                        <span className="text-gray-400 block mb-1">行业经验：</span>
                        <div className="flex flex-wrap gap-1">
                          {(candidate.aiIndustryTags && candidate.aiIndustryTags.length > 0 ? candidate.aiIndustryTags : ['互联网', 'SaaS', '金融科技', '企业服务']).map(ind => (
                            <span key={ind} className="px-2 py-0.5 rounded bg-blue-50/50 border border-blue-100 text-blue-700 text-xs font-bold">#{ind}</span>
                          ))}
                        </div>
                      </div>
                    </div>
                  </div>

                  {/* 七、证书与荣誉 */}
                  <div className="space-y-3 pb-6 border-b border-gray-150">
                    <h2 className="text-[13px] font-black text-gray-950 uppercase tracking-wider border-l-4 border-blue-600 pl-2.5">
                      七、证书与荣誉 / Certifications
                    </h2>

                    <div className="grid grid-cols-1 md:grid-cols-2 gap-3 text-xs text-gray-600 font-semibold">
                      <div className="bg-gray-50/50 p-3 rounded-xl border border-gray-150 space-y-1">
                        <span className="text-gray-400 font-bold block">职业资格证书 / 专业认证：</span>
                        <p className="text-gray-950 font-bold">• 示例企业04 ACP 云计算专家认证 (Alibaba Cloud Certified)</p>
                        <p className="text-gray-950 font-bold">• 软件设计师中级证书 (系统工程协会)</p>
                      </div>

                      <div className="bg-gray-50/50 p-3 rounded-xl border border-gray-150 space-y-1">
                        <span className="text-gray-400 font-bold block">语言证书 / 获奖经历：</span>
                        <p className="text-gray-950 font-bold">• 大学英语六级认证 (CET-6 540分优秀证明)</p>
                        <p className="text-gray-950 font-bold">• 获前司2024年度核心系统重构卓越突破奖</p>
                      </div>
                    </div>

                    <div className="bg-gray-50/50 p-3 rounded-xl border border-gray-150 text-xs text-gray-600 font-semibold space-y-1 mt-2">
                      <span className="text-gray-400 font-bold block">专利 / 论文 / 作品 / 其他补充：</span>
                      <p className="text-gray-950">• 核心参与发明专利《一种高并发多级分布式缓存储备排重系统及实现方法》(申请中)</p>
                      <p className="text-gray-950">• 发表校级分布式并发通道网络调优设计论文一等奖</p>
                    </div>
                  </div>

                  {/* 八、作品集 / 附件材料 */}
                  <div className={`${resumeSectionEnabled('作品集/链接') ? '' : 'hidden'} space-y-3 pb-6 border-b border-gray-150`}>
                    <h2 className="text-[13px] font-black text-gray-950 uppercase tracking-wider border-l-4 border-blue-600 pl-2.5">
                      八、作品集 / 附件材料 / Portfolios & Attachments
                    </h2>

                    <div className="bg-gray-50 p-3 rounded-2xl border border-gray-200 text-xs text-gray-600 font-bold space-y-2.5">
                      <div className="flex justify-between items-center text-gray-900 border-b border-gray-200/50 pb-2">
                        <span className="flex items-center gap-1.5"><span className="text-rose-500 font-bold">📄</span> 原始简历附件：</span>
                        <span className="text-blue-600 hover:underline cursor-pointer" onClick={() => alert('已自动载入原始简历快照PDF...')}>[原始在线简历PDF_1.2MB]</span>
                      </div>
                      <div className="flex justify-between items-center text-gray-900 border-b border-gray-200/50 pb-2">
                        <span className="flex items-center gap-1.5"><span className="text-blue-500">🔗</span> 作品集链接：</span>
                        <span className="text-blue-600 hover:underline cursor-pointer font-mono" onClick={() => alert('跳转作品集：portfolio.example.invalid')}>portfolio.example.invalid</span>
                      </div>
                      <div className="flex justify-between items-center text-gray-900 border-b border-gray-200/50 pb-2">
                        <span className="flex items-center gap-1.5"><span className="text-neutral-900 font-bold">🐙</span> GitHub / 个人主页：</span>
                        <a aria-disabled="true" target="_blank" rel="noreferrer" className="text-blue-600 hover:underline font-mono">portfolio.example.invalid</a>
                      </div>
                      <div className="flex justify-between items-center text-gray-900 border-b border-gray-200/50 pb-2">
                        <span className="flex items-center gap-1.5"><span className="text-amber-500">🏆</span> 证书附件：</span>
                        <span className="text-blue-600 hover:underline cursor-pointer" onClick={() => alert('加载ACP高级证书快照...')}>示例企业04专家ACP高级证书.jpg</span>
                      </div>
                      <div className="flex justify-between items-center text-gray-900">
                        <span className="flex items-center gap-1.5"><span className="text-emerald-500">✉️</span> 推荐信 / 其他材料：</span>
                        <span className="text-blue-600 hover:underline cursor-pointer" onClick={() => alert('下载推荐函证明文件...')}>历任前司工作推荐函证明.pdf</span>
                      </div>
                    </div>
                  </div>

                  {/* 九、自我评价 */}
                  <div className={`${resumeSectionEnabled('自我评价') ? '' : 'hidden'} space-y-3`}>
                    <h2 className="text-[13px] font-black text-gray-950 uppercase tracking-wider border-l-4 border-blue-600 pl-2.5">
                      九、自我评价 / Self Evaluation
                    </h2>

                    <div className="p-4 bg-blue-50/15 border border-blue-100 rounded-2xl space-y-2.5 font-semibold text-xs leading-relaxed">
                      <div className="text-blue-900 font-bold flex items-center gap-1">
                        <Sparkles className="h-4 w-4 text-blue-600 animate-pulse shrink-0" />
                        <span>主审人总结评价：</span>
                      </div>
                      <p className="text-gray-700 font-medium">
                        {highlightText(candidate.aiSummary || '该候选人自学及攻坚能力极强，拥有大型分布式后端架构研发经历。对高并发场景下的数据排重、接口吞吐调优及缓存雪崩等经典架构难题有独特的重构实战方案，完美契合目标岗位。')}
                      </p>

                      <div className="pt-2 border-t border-blue-100/50 space-y-1 text-gray-500 font-medium text-[10.5px]">
                        <p className="font-bold text-gray-800">评价对标方向：</p>
                        <p>1. 具备高吞吐集群核心组件重构的所有硬性大厂履历；</p>
                        <p>2. 在核心网关与多级排重索引自研中，产出过实际的高可用数据支撑结果；</p>
                        <p>3. 熟练掌握 Spring Cloud 生态体系底座，对消息队列吞吐瓶颈分析具有深入认知；</p>
                        <p>4. 性格自驱坚韧，适合用作团队的技术骨干或战术攻坚小组组长。</p>
                      </div>
                    </div>
                  </div>
                </>
              ) : (
                /* If not parsed successfully, display original resume directly with a label and gorgeous styling */
                <div className="space-y-4">
                  <div className="border-b-2 border-amber-500 pb-4 text-center space-y-1.5">
                    <span className="bg-amber-50 text-amber-700 border border-amber-200 px-3 py-1 rounded-full text-[10.5px] font-black">
                      📄 原始投递简历 (未进行 AI 解析)
                    </span>
                    <h1 className="text-sm font-bold text-gray-500 mt-2 font-mono">
                      未检测到可用 AI 解析模板或暂未进行智能结构化解析，直接呈现原始投递文本内容
                    </h1>
                  </div>
                  <div className="p-6 bg-gray-50 border border-gray-150 rounded-2xl font-mono text-xs text-gray-700 leading-relaxed whitespace-pre-wrap select-text min-h-[450px]">
                    {candidate.resumeText || '暂无原始简历文本内容，请检查上传的文件或附件。'}
                  </div>
                </div>
              )}

            </div>
          </div>
        </div>

        {/* Standalone POSITION ASSOCIATION CARD (单独作为一部分) */}
        <div className="bg-white border border-gray-150 p-6 rounded-2xl shadow-xs space-y-4 animate-fade-in">
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 pb-2 border-b border-gray-100">
            <div className="flex items-center space-x-2.5">
              <div className="h-9 w-9 bg-blue-50 text-blue-600 rounded-xl flex items-center justify-center">
                <GitPullRequest className="h-5 w-5 text-blue-600" />
              </div>
              <div>
                <h3 className="font-black text-sm text-gray-950 tracking-tight">关联招聘岗位与流转渠道 / Position Association</h3>
                <p className="text-xs text-gray-400 font-semibold mt-0.5">将候选人指派到本企业的其他在招岗位，或查看跨岗位多投递流转历史</p>
              </div>
            </div>

            {allPositions && allPositions.length > 0 && (
              <div className="flex items-center gap-2 self-start sm:self-auto shrink-0">
                <span className="text-[10.5px] text-gray-400 font-bold hidden sm:inline">添加到在招岗位：</span>
                <select
                  onChange={(e) => {
                    const posId = e.target.value;
                    if (!posId) return;
                    const targetPos = allPositions.find((p: any) => p.id === posId || p.title === posId);
                    if (targetPos) {
                      onUpdateCandidate({
                        ...candidate,
                        position: targetPos.title,
                        status: 'resume_review'
                      });
                      alert(`已成功将候选人「${candidate.name}」添加到现有招聘岗位：【${targetPos.title}】中！`);
                    }
                  }}
                  defaultValue=""
                  className="bg-blue-50 hover:bg-blue-100 text-blue-700 font-bold text-[10.5px] px-3 py-1.5 rounded-xl cursor-pointer border border-blue-200 focus:outline-none transition-all shadow-3xs"
                >
                  <option value="" disabled>选择在招岗位添加到...</option>
                  {allPositions.map((p: any) => (
                    <option key={p.id} value={p.id}>
                      {p.title}
                    </option>
                  ))}
                </select>
              </div>
            )}
          </div>

          <div className="bg-blue-50/40 border border-blue-100/50 p-3 rounded-xl text-[10.5px] leading-relaxed text-blue-800 font-semibold flex items-start gap-2">
            <span className="text-sm">🛡️</span>
            <span>
              <strong className="text-blue-900">多岗位隔离机制已启用：</strong>
              该候选人在不同招聘岗位下的 AI 匹配得分、流程流转及面试反馈完全隔离。以下是该人才在世纪云猎中的全量流转与评分历史。
            </span>
          </div>

          <div className="border border-gray-150 rounded-xl overflow-hidden bg-gray-50/25 mt-2">
            <div className="overflow-x-auto">
              <table className="w-full text-left text-xs border-collapse">
                <thead>
                  <tr className="bg-gray-50 border-b border-gray-150 text-gray-500 font-bold text-xs uppercase tracking-wider">
                    <th className="p-3 pl-4">岗位名称</th>
                    <th className="p-3">部门</th>
                    <th className="p-3">地点</th>
                    <th className="p-3 text-center">AI评分</th>
                    <th className="p-3 text-center">匹配度</th>
                    <th className="p-3 text-center">流程状态</th>
                    <th className="p-3">负责人</th>
                    <th className="p-3 text-right pr-4">更新时间</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-gray-100 font-bold text-gray-700 text-xs">
                  {getCandidateRelations(candidate).map((rel, idx) => (
                    <tr key={idx} className="hover:bg-gray-50/40 bg-white">
                      <td className="p-3 pl-4 text-gray-950 truncate max-w-[110px]">{rel.positionTitle}</td>
                      <td className="p-3 text-gray-500">{rel.department}</td>
                      <td className="p-3 text-gray-500">{rel.location}</td>
                      <td className="p-3 text-center">
                        <span className={`px-1.5 py-0.5 rounded text-[9.5px] font-black ${
                          rel.aiScore >= 80
                            ? 'bg-emerald-50 text-emerald-700'
                            : rel.aiScore >= 60
                              ? 'bg-amber-50 text-amber-700'
                              : 'bg-red-50 text-red-700'
                        }`}>
                          {rel.aiScore}分
                        </span>
                      </td>
                      <td className="p-3 text-center font-mono text-gray-600">{rel.matchRate}%</td>
                      <td className="p-3 text-center">
                        <span className={`px-1.5 py-0.5 rounded-full text-[8.5px] font-black border ${
                          rel.stageStatus === 'Offer' || rel.stageStatus === '待入职'
                            ? 'bg-emerald-50 text-emerald-700 border-emerald-100'
                            : rel.stageStatus === '已淘汰'
                              ? 'bg-red-50 text-red-600 border-red-100'
                              : 'bg-blue-50 text-blue-700 border-blue-100'
                        }`}>
                          {rel.stageStatus}
                        </span>
                      </td>
                      <td className="p-3 text-gray-600">{rel.owner}</td>
                      <td className="p-3 text-right pr-4 font-mono text-gray-400 text-xs">{rel.updatedTime}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        </div>

      </div>

        {/* RIGHT COMPARTMENT: SIDEBAR MODULES (span 5) */}
        <div className="lg:col-span-5 space-y-6">

          {/* MODULE 1: ATTACHMENT & PORTFOLIOS */}
          <div className="bg-white border border-gray-150 p-5 rounded-2xl shadow-xs space-y-4">
            <div className="flex items-center space-x-2 pb-2 border-b border-gray-50">
              <Paperclip className="h-4 text-blue-500" />
              <h3 className="font-bold text-xs text-gray-900 tracking-tight">附件及作品集</h3>
            </div>

            <div className="space-y-2.5">

              {/* Original resume PDF view */}
              <button
                onClick={() => alert('已载入该候选人的原始在线简历PDF文件 (世纪云猎抓取原版)...')}
                className="w-full text-left flex items-center justify-between p-3 border border-gray-150 hover:border-black rounded-xl bg-gray-50/30 transition-all group cursor-pointer"
              >
                <div className="flex items-center space-x-2.5">
                  <div className="h-8 w-8 bg-rose-50 text-rose-600 rounded-lg flex items-center justify-center font-bold text-xs">
                    PDF
                  </div>
                  <div>
                    <span className="font-bold text-xs text-gray-950 block">查看原始简历PDF</span>
                    <span className="text-xs text-gray-400 block mt-0.5">世纪云猎抓取原始快照 (1.2MB)</span>
                  </div>
                </div>
                <Eye className="h-4 w-4 text-gray-300 group-hover:text-black transition-colors" />
              </button>

              {/* GitHub */}
              <a
                aria-disabled="true"
                target="_blank"
                rel="noreferrer"
                className="flex items-center justify-between p-3 border border-gray-150 hover:border-black rounded-xl bg-gray-50/30 transition-all group cursor-pointer"
              >
                <div className="flex items-center space-x-2.5">
                  <div className="h-8 w-8 bg-neutral-900 text-white rounded-lg flex items-center justify-center">
                    <Github className="h-4.5 w-4.5" />
                  </div>
                  <div>
                    <span className="font-bold text-xs text-gray-950 block">GitHub 开源主页</span>
                    <span className="text-xs text-gray-400 block mt-0.5">portfolio.example.invalid</span>
                  </div>
                </div>
                <ExternalLink className="h-3.5 w-3.5 text-gray-300 group-hover:text-black transition-colors" />
              </a>

              {/* Portfolio Link */}
              <button
                onClick={() => alert('正在加载候选人的高并发重构设计作品集与架构文档...')}
                className="w-full text-left flex items-center justify-between p-3 border border-gray-150 hover:border-black rounded-xl bg-gray-50/30 transition-all group cursor-pointer"
              >
                <div className="flex items-center space-x-2.5">
                  <div className="h-8 w-8 bg-blue-50 text-blue-600 rounded-lg flex items-center justify-center">
                    <Globe className="h-4.5 w-4.5" />
                  </div>
                  <div>
                    <span className="font-bold text-xs text-gray-950 block">候选人作品集链接</span>
                    <span className="text-xs text-gray-400 block mt-0.5">portfolio.example.invalid</span>
                  </div>
                </div>
                <ExternalLink className="h-3.5 w-3.5 text-gray-300 group-hover:text-black transition-colors" />
              </button>

              {/* Certifications and others */}
              <div className="p-3 border border-gray-150 rounded-xl bg-gray-50/35 text-xs text-gray-500 font-semibold space-y-1">
                <span className="text-xs text-gray-400 block font-bold uppercase tracking-wider">其他材料与证书</span>
                <div className="flex justify-between items-center text-gray-800">
                  <span>1. 示例企业04专家ACP高级证书.jpg</span>
                  <span className="text-blue-600 hover:underline cursor-pointer" onClick={() => alert('查看ACP证书快照...')}>查看</span>
                </div>
                <div className="flex justify-between items-center text-gray-800">
                  <span>2. 历任前司工作推荐函证明.pdf</span>
                  <span className="text-blue-600 hover:underline cursor-pointer" onClick={() => alert('下载推荐函证明文件...')}>下载</span>
                </div>
              </div>

            </div>
          </div>

          {/* MODULE 2: RECRUITMENT PROCESS */}
          <div className="bg-white border border-gray-150 p-5 rounded-2xl shadow-xs space-y-4">
            <div className="flex items-center justify-between pb-2 border-b border-gray-50">
              <div className="flex items-center space-x-2">
                <CheckCircle2 className="h-4 text-emerald-500" />
                <h3 className="font-bold text-xs text-gray-900 tracking-tight">招聘流程</h3>
              </div>
              <span className="inline-flex items-center gap-1 rounded-lg border border-blue-100 bg-blue-50 px-2.5 py-1 text-xs font-bold text-blue-700" title="流程顺序统一在岗位管理中配置">
                <Sliders className="h-3 w-3" />
                流程来源：岗位管理
              </span>
            </div>

            {false ? (
               <div className="space-y-3 select-none">
                <div className="bg-blue-50/50 text-xs text-blue-800 p-2.5 rounded-xl border border-blue-100 font-bold flex items-start space-x-1.5">
                  <span className="mt-0.5">⚙️</span>
                  <span>您可以通过点击 right 侧的 <span className="font-black text-blue-950">↑</span> / <span className="font-black text-blue-950">↓</span> 箭头，实时调配流程阶段的上下流转顺序。系统将动态重组招聘流转引擎！</span>
                </div>
                <div className="divide-y divide-gray-100 border border-gray-150 rounded-xl overflow-hidden bg-gray-50/20">
                  {nodes.map((node, idx) => (
                    <div key={node.name} className="flex items-center justify-between p-2.5 bg-white hover:bg-gray-50/30 transition-colors">
                      <div className="flex items-center space-x-2.5">
                        <span className="font-mono text-[9.5px] bg-gray-100 text-gray-500 h-5 w-5 rounded-full flex items-center justify-center font-bold">
                          {idx + 1}
                        </span>
                        <div>
                          <div className="text-xs font-black text-gray-900">{node.name}</div>
                          <div className="text-xs text-gray-400 mt-0.5 font-medium">{node.desc}</div>
                        </div>
                      </div>
                      <div className="flex items-center space-x-1">
                        <button
                          onClick={() => moveNodeUp(idx)}
                          disabled={idx === 0}
                          className={`p-1 rounded-lg border transition-all ${
                            idx === 0
                              ? 'text-gray-200 border-gray-100 cursor-not-allowed'
                              : 'text-gray-600 border-gray-250 hover:bg-gray-100 hover:text-black cursor-pointer'
                          }`}
                          title="上移"
                        >
                          <ArrowUp className="h-3 w-3" />
                        </button>
                        <button
                          onClick={() => moveNodeDown(idx)}
                          disabled={idx === nodes.length - 1}
                          className={`p-1 rounded-lg border transition-all ${
                            idx === nodes.length - 1
                              ? 'text-gray-200 border-gray-100 cursor-not-allowed'
                              : 'text-gray-600 border-gray-250 hover:bg-gray-100 hover:text-black cursor-pointer'
                          }`}
                          title="下移"
                        >
                          <ArrowDown className="h-3 w-3" />
                        </button>
                      </div>
                    </div>
                  ))}
                </div>
                <div className="flex justify-between items-center pt-1">
                  <button
                    onClick={resetNodeOrder}
                    className="flex items-center space-x-1 bg-white hover:bg-gray-50 border border-gray-250 text-gray-600 hover:text-black font-bold text-xs px-2.5 py-1.5 rounded-lg cursor-pointer"
                  >
                    <RotateCcw className="h-3 w-3" />
                    <span>恢复默认预设</span>
                  </button>
                  <button
                    onClick={() => setIsEditingOrder(false)}
                    className="bg-black hover:bg-neutral-800 text-white font-bold text-[9.5px] px-4 py-1.5 rounded-lg cursor-pointer shadow-3xs"
                  >
                    完成并生效
                  </button>
                </div>
              </div>
            ) : (
              <>
                {/* Configurable clickable nodes styled clearly in blue and green */}
                <div className="grid grid-cols-3 gap-2">
                  {nodes.map((node) => {
                    const status = getNodeStatus(node.name);
                    return (
                      <button
                        key={node.name}
                        onClick={() => handleNodeClick(node.name)}
                        className={`min-h-[72px] p-3 rounded-2xl border text-center transition-all duration-200 text-xs font-bold cursor-pointer relative hover:-translate-y-0.5 ${(() => {
                          const n = node.name;
                          const tone = n.includes('淘汰') ? ['border-rose-200 bg-rose-50 text-rose-700','border-rose-300 bg-rose-50 text-rose-800 ring-4 ring-rose-50/70','border-rose-100 bg-rose-50/30 text-rose-400 hover:border-rose-200 hover:bg-rose-50/60']
                            : n.includes('Offer') ? ['border-pink-200 bg-pink-50 text-pink-700','border-pink-300 bg-pink-50 text-pink-800 ring-4 ring-pink-50/70','border-pink-100 bg-pink-50/30 text-pink-400 hover:border-pink-200 hover:bg-pink-50/60']
                            : n.includes('入职') ? ['border-emerald-200 bg-emerald-50 text-emerald-700','border-emerald-300 bg-emerald-50 text-emerald-800 ring-4 ring-emerald-50/70','border-emerald-100 bg-emerald-50/30 text-emerald-400 hover:border-emerald-200 hover:bg-emerald-50/60']
                            : n.includes('人才库') ? ['border-teal-200 bg-teal-50 text-teal-700','border-teal-300 bg-teal-50 text-teal-800 ring-4 ring-teal-50/70','border-teal-100 bg-teal-50/30 text-teal-400 hover:border-teal-200 hover:bg-teal-50/60']
                            : n.includes('业务部门简历筛选') || n.includes('业务确认') || n.includes('用人确认') ? ['border-cyan-200 bg-cyan-50 text-cyan-700','border-cyan-300 bg-cyan-50 text-cyan-800 ring-4 ring-cyan-50/70','border-cyan-100 bg-cyan-50/30 text-cyan-400 hover:border-cyan-200 hover:bg-cyan-50/60']
                            : n.includes('业务') || n.includes('二面') || n.includes('复试') ? ['border-orange-200 bg-orange-50 text-orange-700','border-orange-300 bg-orange-50 text-orange-800 ring-4 ring-orange-50/70','border-orange-100 bg-orange-50/30 text-orange-400 hover:border-orange-200 hover:bg-orange-50/60']
                            : n.includes('AI') ? ['border-violet-200 bg-violet-50 text-violet-700','border-violet-300 bg-violet-50 text-violet-800 ring-4 ring-violet-50/70','border-violet-100 bg-violet-50/30 text-violet-400 hover:border-violet-200 hover:bg-violet-50/60']
                            : n.includes('HR') || n.includes('一面') ? ['border-blue-200 bg-blue-50 text-blue-700','border-blue-300 bg-blue-50 text-blue-800 ring-4 ring-blue-50/70','border-blue-100 bg-blue-50/30 text-blue-400 hover:border-blue-200 hover:bg-blue-50/60']
                            : n.includes('笔试') ? ['border-sky-200 bg-sky-50 text-sky-700','border-sky-300 bg-sky-50 text-sky-800 ring-4 ring-sky-50/70','border-sky-100 bg-sky-50/30 text-sky-400 hover:border-sky-200 hover:bg-sky-50/60']
                            : ['border-teal-200 bg-teal-50 text-teal-700','border-teal-300 bg-teal-50 text-teal-800 ring-4 ring-teal-50/70','border-teal-100 bg-teal-50/30 text-teal-400 hover:border-teal-200 hover:bg-teal-50/60'];
                          return status === 'completed' ? `${tone[0]} shadow-[0_1px_2px_rgba(15,23,42,0.03)]` : status === 'in_progress' ? `${tone[1]} border-2 shadow-sm` : tone[2];
                        })()}`}
                      >
                        <div className="flex items-center justify-center gap-1.5"><span>{node.name}</span>{status==='completed'&&<CheckCircle2 className="h-3 w-3 opacity-70"/>}{status==='in_progress'&&<span className="rounded-full bg-white/80 px-1.5 py-0.5 text-xs font-black">当前</span>}</div>
                        <div className="text-xs opacity-65 mt-1 line-clamp-1 font-medium">{broadStageFromLabel(node.name)==='screening' && (status==='completed' || ['interview','offer','onboarded','archived'].includes(candidate.status)) ? '已通过筛选，进入面试候选池' : node.desc}</div>
                      </button>
                    );
                  })}
                </div>

                {!isBusinessView && <div className="pt-2.5 border-t border-gray-50 flex flex-wrap gap-2 justify-end">
                  <button onClick={handleAdvanceProcess} className="bg-blue-600 hover:bg-blue-700 text-white font-bold text-xs px-3 py-1.5 rounded-lg cursor-pointer transition-all shadow-3xs active:scale-95">推进到下一阶段</button>
                  <button onClick={handleMarkSuitable} className="bg-emerald-600 hover:bg-emerald-700 text-white font-bold text-xs px-3 py-1.5 rounded-lg transition-all cursor-pointer shadow-3xs">简历筛选通过</button>
                  <button onClick={handleMarkUnsuitable} className="bg-rose-600 hover:bg-rose-700 text-white font-bold text-xs px-3 py-1.5 rounded-lg transition-all cursor-pointer shadow-3xs">简历不通过</button>
                </div>}
              </>
            )}
            <div className="border-t border-gray-100 pt-3">
              <button onClick={()=>setShowProcessTimeline(v=>!v)} className="flex w-full items-center justify-between rounded-xl bg-gray-50 px-3 py-2 text-left text-xs font-bold text-gray-700 hover:bg-gray-100"><span className="inline-flex items-center gap-1.5"><Clock className="h-3.5 w-3.5 text-blue-600"/>流程时间记录</span><span className="text-xs text-gray-400">{candidateProcessTimeline.length} 条 · {showProcessTimeline?'收起':'查看'}</span></button>
              {showProcessTimeline&&<div className="mt-3 max-h-64 space-y-2 overflow-auto rounded-xl border border-gray-100 bg-white p-3">{candidateProcessTimeline.length?candidateProcessTimeline.map(item=><div key={item.id} className="relative border-l-2 border-blue-100 pl-3"><span className="absolute -left-[5px] top-1.5 h-2 w-2 rounded-full bg-blue-500"/><p className="text-xs font-black text-gray-800">{item.title}</p><p className="mt-0.5 text-xs text-gray-500">{item.detail}</p><p className="mt-0.5 text-xs text-gray-400">{item.at}</p></div>):<p className="py-4 text-center text-xs text-gray-400">暂无流程时间记录</p>}</div>}
            </div>
          </div>

          {/* MODULE 3: INTERVIEW FEEDBACK & EVALUATION */}
          <div id="candidate-evaluation-center" className="scroll-mt-6 bg-white border border-gray-150 p-5 rounded-2xl shadow-xs space-y-4 animate-fade-in">
            <div className="flex flex-wrap items-start justify-between gap-3 border-b border-gray-100 pb-3">
              <div className="flex items-start gap-2">
                <FileText className="mt-0.5 h-4 w-4 text-blue-600" />
                <div>
                  <h3 className="font-extrabold text-xs text-gray-900 tracking-tight">面试评价</h3>
                  <p className="mt-1 text-xs leading-5 text-gray-400">按流程展示每一轮 AI 评价与面试官评价，并结合 AI 简历评价、业务部门反馈形成最终综合面试评价；人工面试官结论优先。</p>
                </div>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                {!isBusinessView && <button type="button" disabled={!nextInterviewRound} onClick={() => { if (!nextInterviewRound) { alert(activeInterviewRecord ? `当前${activeInterviewRecord.interviewRound}仍在推进，请完成后再发起下一轮。` : '当前流程没有可继续发起的面试阶段。'); return; } setArrangeInterviewRound(nextInterviewRound); if (nextInterviewStageType) setArrangeInterviewType(nextInterviewStageType); setShowInterviewModal(true); }} className="rounded-xl bg-blue-600 px-3 py-2 text-xs font-bold text-white disabled:bg-gray-200 disabled:text-gray-400">{activeInterviewRecord?'当前有面试进行中':nextInterviewRound?`发起${nextInterviewRound}`:'暂无下一轮'}</button>}
                {(!isBusinessView || hasInterviewOutcome) && <button type="button" onClick={() => { setSelectedInterviewRecordId(''); setIsInterviewDetailOpen(true); }} className="rounded-xl border border-gray-200 bg-white px-3 py-2 text-xs font-bold text-gray-700 hover:bg-gray-50">完整面试档案</button>}
                {hasInterviewOutcome && <button type="button" onClick={downloadCompleteInterviewReport} className="inline-flex items-center gap-1 rounded-xl bg-violet-600 px-3 py-2 text-xs font-bold text-white"><Download className="h-3.5 w-3.5"/>下载完整面试报告</button>}
              </div>
            </div>

            {candidateInterviewRecords.length === 0 ? <div className="rounded-xl border border-dashed border-gray-200 bg-gray-50 p-5 text-center"><p className="text-xs font-bold text-gray-600">尚无面试反馈</p><p className="mt-1 text-xs text-gray-400">面试按岗位流程逐轮推进；同一候选人同一时间只能存在一个进行中的面试。</p></div> : <div className="space-y-3">
              {candidateInterviewRecords.map(record => {
                const ev = interviewEvaluationFor(record);
                const type = record.interviewStageType || (record.interviewerRole.includes('业务')?'business':record.interviewerRole.includes('AI')?'ai':'hr');
                const typeLabel = type==='business'?'业务部门面试':type==='ai'?'AI 面试':'HR 面试';
                const generated = Boolean(ev || record.aiSummaryStatus==='generated' || record.reportGeneratedAt);
                const resultText = record.result==='passed'?'通过':record.result==='rejected'?'不通过':record.result==='pending'?'待定':'待确认';
                return <section key={record.id} className={`rounded-2xl border p-4 ${type==='business'?'border-amber-200 bg-amber-50/25':type==='ai'?'border-violet-150 bg-violet-50/25':'border-blue-150 bg-blue-50/25'}`}>
                  <div className="flex flex-wrap items-start justify-between gap-3">
                    <div><div className="flex items-center gap-2"><span className="rounded-lg bg-white px-2 py-1 text-xs font-black text-gray-700">{record.interviewRound}</span><span className="text-xs font-black text-gray-900">{typeLabel}</span><span className={`rounded-full px-2 py-0.5 text-xs font-black ${record.result==='passed'?'bg-emerald-100 text-emerald-700':record.result==='rejected'?'bg-rose-100 text-rose-700':'bg-amber-100 text-amber-700'}`}>{resultText}</span></div><p className="mt-1 text-xs text-gray-400">{record.interviewer} · {record.interviewTime}</p></div>
                    <div className="flex gap-2">{generated && <><button onClick={() => { setSelectedInterviewRecordId(record.id); setIsInterviewDetailOpen(true); }} className="rounded-lg border border-violet-200 bg-white px-2.5 py-1.5 text-xs font-bold text-violet-700">查看 AI 报告</button><button onClick={() => downloadInterviewRecordReport(record)} className="inline-flex items-center gap-1 rounded-lg bg-violet-600 px-2.5 py-1.5 text-xs font-bold text-white"><Download className="h-3 w-3"/>下载本轮报告</button></>}</div>
                  </div>
                  {generated ? <div className="mt-3 grid gap-2 lg:grid-cols-2"><div className="rounded-xl border border-white bg-white p-3"><p className="text-xs font-black text-gray-500">面试官反馈</p><p className="mt-1 text-xs leading-5 text-gray-700">{ev?.humanEvaluation || ev?.processNotes || '面试官未填写文字评价，采用 AI 评价作为本轮评价正文。'}</p><p className="mt-2 text-xs font-bold text-gray-500">确认结果：{ev?.humanConfirmed || type==='ai' ? resultText : '待本轮面试官确认'}</p></div><div className="rounded-xl border border-violet-100 bg-violet-50/70 p-3"><div className="flex items-center justify-between"><p className="text-xs font-black text-violet-700">AI 评价参考</p><span className="text-xs font-black text-violet-700">{ev?.aiScore ?? record.aiScore ?? '—'}</span></div><p className="mt-1 text-xs leading-5 text-violet-800/80">{ev?.aiEvaluation || 'AI 总结已生成，可进入完整面试档案查看。'}</p></div></div> : <div className="mt-3 rounded-xl border border-dashed border-gray-200 bg-white/60 p-3 text-xs text-gray-400">本轮尚未完成，结束面试后才生成 AI 总结与评价。</div>}
                </section>;
              })}
            </div>}

            {isBusinessView && businessEvaluationSlot && <div id="business-interview-feedback" className="rounded-2xl border border-amber-200 bg-amber-50/30 p-4">{businessEvaluationSlot}</div>}

            {candidateInterviewRecords.length > 0 && (() => {
              const finishedEvaluations = candidateInterviewRecords.map(record => ({ record, evaluation: interviewEvaluationFor(record) })).filter(item => item.evaluation || item.record.aiSummaryStatus === 'generated');
              const humanRejected = finishedEvaluations.some(item => item.evaluation?.humanConfirmed && item.evaluation.humanResult === 'rejected');
              const humanConfirmed = finishedEvaluations.filter(item => item.evaluation?.humanConfirmed);
              const humanPassed = humanConfirmed.filter(item => item.evaluation?.humanResult === 'passed');
              const scores = finishedEvaluations.flatMap(item => [item.evaluation?.aiScore, item.evaluation?.humanScore]).filter((value): value is number => typeof value === 'number');
              const finalScore = scores.length ? Math.round(scores.reduce((sum, value) => sum + value, 0) / scores.length) : (candidate.aiInterviewScore || latestCandidateInterviewEvaluation?.aiScore || 0);
              const finalResult = humanRejected ? '不通过' : humanConfirmed.length >= 2 && humanPassed.length === humanConfirmed.length ? '建议通过' : '待人工确认';
              return <section className={`rounded-2xl border p-4 ${humanRejected ? 'border-rose-200 bg-rose-50/35' : finalResult === '建议通过' ? 'border-emerald-200 bg-emerald-50/35' : 'border-violet-200 bg-violet-50/30'}`}>
                <div className="flex flex-wrap items-start justify-between gap-3"><div><div className="flex items-center gap-2"><ShieldCheck className="h-4 w-4 text-violet-600"/><h4 className="text-xs font-black text-gray-950">AI 综合面试评价</h4></div><p className="mt-1 text-xs text-gray-500">融合简历、AI 面试转写、HR评价、业务面试官评价与业务反馈；任何具备决策权的人工面试官“不通过”都会优先于 AI 推荐。</p></div><div className="flex items-center gap-2"><span className={`rounded-full px-2.5 py-1 text-xs font-black ${humanRejected ? 'bg-rose-100 text-rose-700' : finalResult === '建议通过' ? 'bg-emerald-100 text-emerald-700' : 'bg-amber-100 text-amber-700'}`}>{finalResult}</span>{finalScore > 0 && <span className="rounded-xl bg-white px-3 py-1.5 text-xs font-black text-violet-700">{finalScore}分</span>}</div></div>
                <div className="mt-3 grid gap-2 md:grid-cols-3"><div className="rounded-xl bg-white p-3"><p className="text-xs font-black text-blue-700">AI 简历评价</p><p className="mt-1 text-xs leading-5 text-gray-600">{candidate.aiSummary || candidate.aiEvaluation?.recommendationReasons?.join('；') || '岗位履历与能力证据已完成 AI 分析。'}</p></div><div className="rounded-xl bg-white p-3"><p className="text-xs font-black text-amber-700">业务部门反馈</p><p className="mt-1 text-xs leading-5 text-gray-600">{businessResumeFeedback.evaluation || businessResumeFeedback.decision?.note || '暂无额外业务简历反馈，后续以业务面试评价为准。'}</p></div><div className="rounded-xl bg-white p-3"><p className="text-xs font-black text-violet-700">综合判断依据</p><p className="mt-1 text-xs leading-5 text-gray-600">{humanRejected ? '存在人工面试官“不通过”结论，系统锁定不通过，AI不得覆盖。' : humanConfirmed.length >= 2 ? '多轮人工评价已完成，AI结合各轮证据形成综合建议。' : '人工评价尚未全部完成，AI只展示阶段性总结，不自动替代面试官决策。'}</p></div></div>
              </section>;
            })()}

            {!isBusinessView && <div className="rounded-xl border border-gray-150 bg-gray-50/70 p-3"><label className="text-xs font-black text-gray-500">HR 综合备注</label><textarea value={candidate.reviewerNotes || ''} onChange={(e) => onUpdateCandidate({...candidate, reviewerNotes:e.target.value})} rows={2} placeholder="记录跨轮次的招聘判断、后续安排或 Offer 关注点……" className="mt-2 w-full resize-none rounded-xl border border-gray-200 bg-white p-3 text-xs leading-5 outline-none"/></div>}
          </div>

          {/* AIScoreDetailsModal and DuplicateCheckDrawer overlays */}
          {isAiModalOpen && (
            <AIScoreDetailsModal
              candidate={candidate}
              isOpen={isAiModalOpen}
              onClose={() => setIsAiModalOpen(false)}
              onUpdateCandidate={onUpdateCandidate}
              customEvaluation={customEvaluation}
            />
          )}

          {isDupDrawerOpen && (
            <DuplicateCheckDrawer
              candidate={candidate}
              isOpen={isDupDrawerOpen}
              onClose={() => setIsDupDrawerOpen(false)}
              onUpdateCandidate={onUpdateCandidate}
              allCandidates={allCandidates}
            />
          )}

          {/* Transfer to Talent Pool Modal */}
          {showTransferModal && (
            <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-xs select-none">
              <div className="bg-white rounded-3xl border border-gray-150 p-6 w-full max-w-md shadow-2xl animate-scale-in">
                <div className="flex items-center space-x-2.5 pb-4 border-b border-gray-150">
                  <div className="h-9 w-9 bg-blue-50 text-blue-600 rounded-xl flex items-center justify-center">
                    <Folder className="h-5 w-5 text-blue-500" />
                  </div>
                  <div>
                    <h3 className="font-black text-sm text-gray-950">转入企业人才备存库</h3>
                    <p className="text-xs text-gray-400 font-semibold mt-0.5 font-sans">请选择细分的目标人才库类别</p>
                  </div>
                </div>

                <div className="py-5 space-y-4">
                  <div className="p-3 bg-gray-50 rounded-2xl border border-gray-200 flex items-center space-x-3">
                    <span className="h-8 w-8 bg-blue-600 text-white rounded-full flex items-center justify-center font-bold text-xs">
                      {candidate.name ? candidate.name.substring(0, 1) : '👤'}
                    </span>
                    <div>
                      <p className="font-bold text-xs text-gray-950">{candidate.name}</p>
                      <p className="text-xs text-gray-400 font-semibold mt-0.5 font-sans">当前意向岗位：{candidate.position}</p>
                    </div>
                  </div>

                  <div className="space-y-2">
                    <label className="text-[10.5px] text-gray-500 font-black uppercase tracking-wider block font-sans">可选择的目标分类层级：</label>
                    <div className="max-h-52 overflow-y-auto space-y-1.5 pr-1 font-sans">
                      {getTalentPoolFolders().map((folder: any) => {
                        const isSelected = selectedFolderId === folder.id;
                        return (
                          <button
                            key={folder.id}
                            type="button"
                            onClick={() => setSelectedFolderId(folder.id)}
                            className={`w-full flex items-center justify-between p-3 rounded-xl border text-left transition-all cursor-pointer ${
                              isSelected
                                ? 'border-blue-600 bg-blue-50 text-blue-700 font-bold'
                                : 'border-gray-200 bg-white text-gray-700 hover:border-gray-400'
                            }`}
                          >
                            <span className="text-xs truncate font-bold">{folder.name}</span>
                            <span className={`text-xs px-2 py-0.5 rounded-full font-bold ${
                              isSelected ? 'bg-blue-600 text-white' : 'bg-gray-100 text-gray-500'
                            }`}>
                              {folder.id === 'all' ? '默认' : '特定'}
                            </span>
                          </button>
                        );
                      })}
                    </div>
                  </div>
                </div>

                <div className="flex items-center justify-end space-x-2 border-t border-gray-150 pt-4 font-sans">
                  <button
                    type="button"
                    onClick={() => setShowTransferModal(false)}
                    className="px-4 py-2 bg-gray-50 hover:bg-gray-100 text-gray-700 text-xs font-bold rounded-xl border border-gray-200 transition-all cursor-pointer"
                  >
                    取消
                  </button>
                  <button
                    type="button"
                    onClick={handleConfirmTransfer}
                    className="px-4 py-2 bg-blue-600 hover:bg-blue-700 text-white text-xs font-black rounded-xl transition-all shadow-sm cursor-pointer"
                  >
                    确认转移并归档
                  </button>
                </div>
              </div>
            </div>
          )}

          <ScheduleModal
            open={showInterviewModal}
            candidates={allCandidates}
            positions={allPositions as JobPosition[]}
            organization={interviewOrganization}
            events={profileScheduleEvents}
            rules={candidateBookingRules}
            initialCandidateId={candidate.id}
            initialInterviewType={nextInterviewStageType || undefined}
            onClose={()=>setShowInterviewModal(false)}
            onSubmit={handleProfileScheduleSubmit}
          />


        </div>

      </div>

      {isInterviewDetailOpen && (
        <CandidateInterviewDetailView
          candidate={candidate}
          initialRecordId={selectedInterviewRecordId}
          processStages={nodes}
          resumeTemplateName={activeResumeTemplate?.name}
          onBack={() => { setIsInterviewDetailOpen(false); setSelectedInterviewRecordId(''); }}
        />
      )}

    </div>
  );
}
