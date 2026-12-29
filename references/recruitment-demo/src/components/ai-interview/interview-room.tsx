/* 招聘演示副本，已适配虚构数据与本地运行。 */
import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  ArrowLeft, Bot, Camera, CameraOff, CheckCircle2, ChevronDown, ChevronLeft, ChevronRight, ChevronUp, FileText,
  Lightbulb, LockKeyhole, Mic, MicOff, MonitorUp, Paperclip, PhoneOff, RefreshCw, Save,
  ShieldCheck, Sparkles, UserRoundCog, Video
} from 'lucide-react';
import { Candidate } from '../../types';
import CandidateResumePanel from './candidate-resume-panel';
import {
  AI_PROMPT_TEMPLATES_STORAGE_KEY, INITIAL_INTERVIEW_RECORDS,
  INTERVIEW_EVALUATIONS_STORAGE_KEY, RECORDS_STORAGE_KEY
} from './interview-data';
import { readOrganization } from './organization-data';
import {
  AiPromptTemplate, AiReminderFrequency, InterviewEvaluation, InterviewEvent,
  InterviewRecord, InterviewResult, InterviewStatus
} from './interview-types';

interface InterviewRoomProps {
  event?: InterviewEvent;
  candidate?: Candidate;
  candidates?: Candidate[];
  role: 'hr' | 'business' | 'candidate';
  onClose?: () => void;
  onLeave?: () => void;
  compactCandidateOnly?: boolean;
}

type PanelKey = 'resume' | 'assistant' | 'evaluation' | 'collaboration';
type HumanTranscriptItem = { role: 'candidate' | 'assistant'; text: string; at: string };

function readStorage<T>(key:string,fallback:T):T {
  try { const value=localStorage.getItem(key); return value?JSON.parse(value) as T:fallback; } catch { return fallback; }
}
function writeStorage<T>(key:string,value:T){ localStorage.setItem(key,JSON.stringify(value)); }
function clamp(value:number,min:number,max:number){ return Math.min(max,Math.max(min,value)); }

const DEFAULT_PROMPT='根据候选人最新回答，结合岗位要求与候选人简历证据，提醒面试官优先追问：事实真实性、个人贡献、量化结果、决策逻辑、失败复盘和岗位风险。不要重复已确认的信息。';
const DEFAULT_AI_INTERVIEWER_PROMPT='你是世纪云猎 AI 面试官。围绕岗位核心能力进行结构化面试。每次只提出一个问题，并根据候选人的上一轮回答继续深挖：个人贡献、量化结果、关键决策、失败复盘、证据真实性和岗位风险。避免重复问题。';
const AI_QUESTIONS=[
  '请用 2 分钟介绍一个最能体现你岗位能力的项目，并说明你个人承担的部分。',
  '这个项目最关键的业务指标是什么？你采取了什么动作，最终结果如何？',
  '如果重新做一次，你会改变哪个关键决策？为什么？',
  '请举例说明一次跨团队冲突，你是如何推动达成结果的？',
  '结合这个岗位，你认为自己最大的优势与需要补足的能力分别是什么？'
];
const HR_AI_PROCESS_DEMO = [
  { time: '14:00:08', title: '候选人进入面试间', detail: '设备检测通过，摄像头、麦克风和网络状态正常。', status: '已完成' },
  { time: '14:01:32', title: '岗位能力介绍', detail: '完成项目背景、个人职责和业务目标介绍。', status: '已完成' },
  { time: '14:04:16', title: '项目结果追问', detail: '已识别量化结果：核心转化率提升 18%。', status: '已完成' },
  { time: '14:07:45', title: '个人贡献核验', detail: '正在核实关键动作、决策依据与团队贡献边界。', status: '进行中' },
  { time: '待开始', title: '岗位风险与复盘', detail: '将核实失败案例、能力短板和岗位适配风险。', status: '待开始' }
];
const FREQUENCY_LABELS:Record<AiReminderFrequency,string>={1:'很低',2:'低',3:'标准',4:'高',5:'很高'};

function FrequencyButtons({value,onChange,dark=true}:{value:AiReminderFrequency;onChange:(v:AiReminderFrequency)=>void;dark?:boolean}){
  return <div className="grid grid-cols-5 gap-1.5">{([1,2,3,4,5] as AiReminderFrequency[]).map(level=><button key={level} type="button" onClick={()=>onChange(level)} className={`rounded-lg border py-2 text-xs font-bold transition ${value===level?(dark?'border-violet-400 bg-violet-600 text-white':'border-violet-300 bg-violet-50 text-violet-700'):(dark?'border-white/10 bg-white/5 text-slate-400 hover:bg-white/10':'border-slate-200 bg-white text-slate-500 hover:bg-slate-50')}`}>{level}<span className="ml-1 hidden 2xl:inline">{FREQUENCY_LABELS[level]}</span></button>)}</div>;
}

function PanelCard({title,icon,active,onToggle,children,badge}:{title:string;icon:React.ReactNode;active:boolean;onToggle:()=>void;children:React.ReactNode;badge?:string}){
  return <section className={`w-full min-w-0 overflow-hidden rounded-xl border transition ${active?'border-blue-400/40 bg-white/7':'border-white/10 bg-white/5'}`}>
    <button type="button" onClick={onToggle} className="flex w-full items-center gap-2 px-3 py-3 text-left">
      <span className="text-blue-300">{icon}</span><span className="room-panel-title text-sm font-black text-white">{title}</span>{badge&&<span className="ml-auto mr-1 rounded-full bg-violet-500/15 px-2 py-0.5 text-sm font-bold text-violet-200">{badge}</span>}{active?<ChevronUp className="h-3.5 w-3.5 text-slate-400"/>:<ChevronDown className="h-3.5 w-3.5 text-slate-400"/>}
    </button>
    {active&&<div className="border-t border-white/10 p-3">{children}</div>}
  </section>;
}

export default function InterviewRoom({event,candidate:initialCandidate,candidates,onClose,onLeave,role,compactCandidateOnly}:InterviewRoomProps){
  const initialRoomCandidates=(candidates?.length?candidates:(initialCandidate?[initialCandidate]:[]));
  const [activeCandidateId,setActiveCandidateId]=useState(initialCandidate?.id||initialRoomCandidates[0]?.id||event?.candidateId||'');
  const candidate=initialRoomCandidates.find(item=>item.id===activeCandidateId)||initialCandidate||initialRoomCandidates[0];
  const evaluationKey=event?.id&&event.interviewFormat==='group'&&candidate?.id?`${event.id}:${candidate.id}`:event?.id;
  const [step,setStep]=useState<'device'|'room'>(()=>event?.interviewStageType==='ai'&&role==='hr'?'room':'device');
  const [micOn,setMicOn]=useState(true);
  const [cameraOn,setCameraOn]=useState(true);
  const [testing,setTesting]=useState(false);
  const [deviceStatus,setDeviceStatus]=useState<'idle'|'ok'|'blocked'>('idle');
  const [stream,setStream]=useState<MediaStream|null>(null);
  const localVideoRef=useRef<HTMLVideoElement|null>(null);
  const screenStreamRef=useRef<MediaStream|null>(null);
  const [screenSharing,setScreenSharing]=useState(false);
  const [expandedPanel,setExpandedPanel]=useState<PanelKey|null>('assistant');
  const [videoLayout,setVideoLayout]=useState<'balanced'|'candidate'|'interviewer'>('balanced');
  const [workspaceCollapsed,setWorkspaceCollapsed]=useState(false);
  const [promptExpanded,setPromptExpanded]=useState(false);
  const [frequency,setFrequency]=useState<AiReminderFrequency>(event?.aiReminderFrequency||3);
  const [questionMode,setQuestionMode]=useState<'followup'|'deep'|'resume'|'competency'|'risk'>('followup');
  const [pendingDays,setPendingDays]=useState<1|2|3>(2);
  const [prompt,setPrompt]=useState(event?.aiPromptText||(event?.interviewStageType==='ai'?DEFAULT_AI_INTERVIEWER_PROMPT:DEFAULT_PROMPT));
  const [templateName,setTemplateName]=useState(event?.interviewStageType==='ai'?'AI面试官通用模板':'岗位通用追问');
  const [templates,setTemplates]=useState<AiPromptTemplate[]>(()=>readStorage(AI_PROMPT_TEMPLATES_STORAGE_KEY,[]));
  const [latestAnswer,setLatestAnswer]=useState('我负责从需求调研到上线复盘的完整链路，最终核心转化率提升了约 18%。');
  const [aiHint,setAiHint]=useState('建议追问：18% 的提升基线是什么？候选人本人具体负责哪些动作？如何排除同期活动等外部因素？');
  const [humanTranscript,setHumanTranscript]=useState<HumanTranscriptItem[]>([]);
  const [processScore,setProcessScore]=useState(85);
  const [processNotes,setProcessNotes]=useState('');
  const [humanResult,setHumanResult]=useState<'passed'|'rejected'|''>('');
  const [humanText,setHumanText]=useState('');
  const [aiQuestionIndex,setAiQuestionIndex]=useState(0);
  const [aiTranscript,setAiTranscript]=useState<{role:'ai'|'candidate';text:string}[]>([{role:'ai',text:AI_QUESTIONS[0]}]);
  const [aiAnswer,setAiAnswer]=useState('');
  const [aiFinished,setAiFinished]=useState(false);
  const [assistantLoading,setAssistantLoading]=useState(false);
  const [aiReplyLoading,setAiReplyLoading]=useState(false);
  const [reportLoading,setReportLoading]=useState(false);
  const [feedbackReminder,setFeedbackReminder]=useState(false);
  const [techQuery,setTechQuery]=useState('');
  const [invitedTechIds,setInvitedTechIds]=useState<string[]>([]);
  const [collaborationMessage,setCollaborationMessage]=useState('');
  const [evaluation,setEvaluation]=useState<InterviewEvaluation|undefined>(()=>readStorage<InterviewEvaluation[]>(INTERVIEW_EVALUATIONS_STORAGE_KEY,[]).find(item=>item.eventId===evaluationKey));

  const organization=useMemo(()=>readOrganization(),[]);
  const activeMembers=organization.members.filter(member=>member.employmentStatus==='active');
  const roomCandidates=initialRoomCandidates;
  const roomCandidateNames=event?.candidateNames?.length?event.candidateNames:(roomCandidates.length?roomCandidates.map(item=>item.name):[event?.candidateName||'候选人']);
  const roomInterviewers=organization.members.filter(member=>event?.interviewerIds?.includes(member.id));
  const techMembers=activeMembers.filter(member=>{
    const department=organization.departments.find(dep=>dep.id===member.departmentId);
    const keyword=`${member.name}${member.title}${department?.name||''}`.toLowerCase();
    return keyword.includes(techQuery.trim().toLowerCase());
  });

  useEffect(()=>{ if(localVideoRef.current)localVideoRef.current.srcObject=stream; },[stream,step]);
  useEffect(()=>{setEvaluation(readStorage<InterviewEvaluation[]>(INTERVIEW_EVALUATIONS_STORAGE_KEY,[]).find(item=>item.eventId===evaluationKey));},[evaluationKey]);
  useEffect(()=>()=>{ stream?.getTracks().forEach(track=>track.stop()); screenStreamRef.current?.getTracks().forEach(track=>track.stop()); },[stream]);

  const isPersonalMeeting=event?.type==='personal-reminder'||event?.type==='recruiting-meeting';
  const isAiInterview=event?.interviewStageType==='ai';
  const canHumanEvaluate=!isAiInterview&&!isPersonalMeeting&&((event?.interviewStageType==='hr'&&role==='hr')||(event?.interviewStageType==='business'&&role==='business'));
  const candidateName=isPersonalMeeting?(event?.title||'会议'):(candidate?.name||event?.candidateName||'候选人');
  const interviewerLabel=isAiInterview?'AI 面试官':isPersonalMeeting?(event?.interviewer||'参会人'):(roomInterviewers.length?roomInterviewers.map(member=>member.name).join('、'):event?.interviewer||'面试官');
  const round=(event?.interviewRound||'一面').split('·')[0].trim();
  const preparedQuestions=useMemo(()=>{const fromCandidate=(candidate?.suggestedQuestions||[]).filter(Boolean);const fromPosition=event?.aiPromptText?[`结合岗位要求核实：${event.aiPromptText.slice(0,72)}${event.aiPromptText.length>72?'…':''}`]:[];return [...fromCandidate,...fromPosition,...AI_QUESTIONS].slice(0,6);},[candidate?.suggestedQuestions,event?.aiPromptText]);
  const previousEvaluations=useMemo(()=>readStorage<InterviewEvaluation[]>(INTERVIEW_EVALUATIONS_STORAGE_KEY,[]).filter(item=>item.candidateId===(candidate?.id||event?.candidateId)&&item.eventId!==evaluationKey).slice(0,3),[candidate?.id,event?.candidateId,evaluationKey]);
  const aiScore=evaluation?.aiScore||candidate?.aiInterviewScore||Math.min(94,Math.max(78,(candidate?.matchScore||82)+3));
  const title=useMemo(()=>isPersonalMeeting?'在线会议间':isAiInterview?'AI 面试间':role==='candidate'?'候选人面试间':role==='business'?'业务部门面试间':'HR 面试间',[role,isPersonalMeeting,isAiInterview]);

  const syncInterviewRecord=(nextEvaluation:InterviewEvaluation,status:InterviewStatus,result:InterviewResult,patch:Partial<InterviewRecord>={})=>{
    if(!event?.id||event.type!=='candidate-interview')return;
    const records=readStorage<InterviewRecord[]>(RECORDS_STORAGE_KEY,INITIAL_INTERVIEW_RECORDS);
    const recordId=event.interviewFormat==='group'&&candidate?.id?`record-${event.id}-${candidate.id}`:`record-${event.id}`;
    const existing=records.find(record=>record.eventId===event.id&&record.candidateId===(candidate?.id||event.candidateId))||records.find(record=>record.id===recordId)||records.find(record=>record.candidateId===(candidate?.id||event.candidateId)&&record.interviewTime.startsWith(event.date));
    const [sh,sm]=event.startTime.split(':').map(Number);const [eh,em]=event.endTime.split(':').map(Number);
    const duration=Math.max(30,eh*60+em-(sh*60+sm));
    const next:InterviewRecord={
      id:existing?.id||recordId,eventId:event.id,candidateId:candidate?.id||event.candidateId||'',candidateName,
      source:existing?.source||event.source||'面试系统',positionTitle:event.positionTitle||candidate?.position||'',
      interviewRound:round,interviewer:event.interviewer||interviewerLabel,
      interviewerRole:event.interviewStageType==='ai'?'AI面试官':event.interviewStageType==='business'?'业务面试官':'HR',
      interviewTime:`${event.date} ${event.startTime}`,durationMinutes:duration,status,result,
      interviewStageType:event.interviewStageType||'hr',feedbackRequired:status==='feedback-pending',
      aiSummaryStatus:'generated',aiScore:nextEvaluation.aiScore,combinedScore:nextEvaluation.combinedScore,
      combinedEvaluation:nextEvaluation.combinedEvaluation,candidateInviteLink:event.candidateBookingLink||event.meetingLink,
      interviewerInviteLink:event.interviewerMeetingLink,reportGeneratedAt:nextEvaluation.aiReportGeneratedAt||new Date().toISOString(),
      ...patch
    };
    writeStorage(RECORDS_STORAGE_KEY,[next,...records.filter(record=>record.id!==next.id)]);
    window.dispatchEvent(new CustomEvent('s-ai-interview:records-changed'));
  };

  // 延用原型的模拟状态，避免申请设备权限。
  const testDevices=async()=>{ setDeviceStatus('ok'); };

  const saveTemplate=()=>{
    const item:AiPromptTemplate={id:`tpl-${Date.now()}`,name:templateName.trim()||'未命名模板',prompt,frequency,createdAt:new Date().toISOString()};
    const next=[item,...templates];setTemplates(next);writeStorage(AI_PROMPT_TEMPLATES_STORAGE_KEY,next);
  };

  const fallbackHint=(answer:string,mode=questionMode)=>{
    const prefix=mode==='deep'?'深究：':mode==='resume'?'基于简历：':mode==='competency'?'岗位能力：':mode==='risk'?'风险核验：':'追问：';
    if(mode==='resume')return `${prefix}请结合候选人简历中的具体公司、项目或成果，核实本人角色、关键动作与量化结果。`;
    if(mode==='competency')return `${prefix}请围绕岗位JD的核心能力，要求候选人给出一个真实场景、本人决策和可验证结果。`;
    if(mode==='risk')return `${prefix}请针对履历跳跃、成果归因、项目真实性或能力缺口选择一个最需要核实的风险点继续提问。`;
    return answer.includes('18%')||answer.includes('提升')?`${prefix}这个提升的计算口径、基线和观察周期分别是什么？你本人负责的关键动作有哪些？请给出一个失败或反例来验证判断。`:`${prefix}请让候选人给出具体场景、个人动作、量化结果和复盘证据，避免停留在团队层面的概述。`;
  };

  const requestAssistant=async(answer:string,mode:typeof questionMode=questionMode)=>{
    const trimmed=answer.trim();if(!trimmed)return;setAssistantLoading(true);
    const at=new Date().toISOString();
    setHumanTranscript(current=>[...current,{role:'candidate',text:trimmed,at}]);
    // 使用原包已提供的本地提示。
    const hint=fallbackHint(trimmed,mode);
    setAiHint(hint);setHumanTranscript(current=>[...current,{role:'assistant',text:hint,at:new Date().toISOString()}]);
    setAssistantLoading(false);
  };

  useEffect(()=>{
    if(step!=='room'||isPersonalMeeting||isAiInterview||role==='candidate'||!latestAnswer.trim())return;
    const delayByFrequency:Record<AiReminderFrequency,number>={1:5200,2:3800,3:2600,4:1600,5:900};
    const timer=window.setTimeout(()=>{void requestAssistant(latestAnswer);},delayByFrequency[frequency]);
    return()=>window.clearTimeout(timer);
  },[latestAnswer,frequency,step,isPersonalMeeting,isAiInterview,role,prompt,previousEvaluations]);

  // 由调用处使用自带示例总结。
  const requestSummary=async(_transcript:{role:string;text:string}[]):Promise<null>=>null;

  const generateAiReportAfterFinish=async()=>{
    if(!event?.id)return evaluation||null;
    const current=readStorage<InterviewEvaluation[]>(INTERVIEW_EVALUATIONS_STORAGE_KEY,[]);
    const existing=current.find(item=>item.eventId===evaluationKey);
    if(existing?.aiReportGeneratedAt){setEvaluation(existing);return existing;}
    const transcript=isAiInterview
      ? aiTranscript
      : (humanTranscript.length?humanTranscript.map(item=>({role:item.role,text:item.text})):[{role:'candidate',text:latestAnswer.trim()||'候选人已完成本轮回答。'},{role:'assistant',text:aiHint}]);
    const serverEval=await requestSummary(transcript);const finalAiScore=Number(serverEval?.overallScore)||aiScore;const now=new Date().toISOString();
    const entry:InterviewEvaluation={
      ...(existing||{}),eventId:evaluationKey||event.id,candidateId:candidate?.id||event.candidateId||'',aiScore:finalAiScore,
      aiEvaluation:serverEval?.reportText||`AI 已根据${round}面试过程自动生成面试总结，完成岗位能力证据、回答结构、项目贡献与风险点分析。`,
      aiStrengths:Array.isArray(serverEval?.pros)?serverEval.pros:['表达结构清晰','能够回应岗位核心问题','具备一定结果证据'],
      aiRisks:Array.isArray(serverEval?.cons)?serverEval.cons:['关键成果归因与部分细节建议结合人工评价确认'],
      processScore,processNotes:processNotes.trim()||undefined,combinedScore:finalAiScore,
      combinedEvaluation:serverEval?.reportText||'当前为 AI 面试总结；人工面试只需确认通过或不通过。',
      aiReportGeneratedAt:now,updatedAt:now
    };
    const next=[entry,...current.filter(item=>item.eventId!==evaluationKey)];writeStorage(INTERVIEW_EVALUATIONS_STORAGE_KEY,next);setEvaluation(entry);return entry;
  };

  const submitAiAnswer=async()=>{
    if(!aiAnswer.trim()||aiFinished||aiReplyLoading)return;
    const answer=aiAnswer.trim();const next=[...aiTranscript,{role:'candidate' as const,text:answer}];setAiTranscript(next);setAiAnswer('');
    const answered=next.filter(item=>item.role==='candidate').length;if(answered>=AI_QUESTIONS.length){setAiFinished(true);return;}
    setAiReplyLoading(true);
    // 原包内置面试题按答题顺序显示。
    const reply=AI_QUESTIONS[Math.min(answered,AI_QUESTIONS.length-1)];
    setAiTranscript(previous=>[...previous,{role:'ai',text:reply}]);setAiQuestionIndex(Math.min(answered,AI_QUESTIONS.length-1));
    setAiReplyLoading(false);
  };

  const finishAiInterview=async()=>{
    setReportLoading(true);setAiFinished(true);const entry=await generateAiReportAfterFinish();
    if(entry){const result:InterviewResult=entry.aiScore>=75?'passed':'rejected';syncInterviewRecord(entry,'completed',result,{feedbackRequired:false,feedbackConfirmedAt:new Date().toISOString(),candidateNotificationStatus:'pending'});}
    setReportLoading(false);
  };

  const toggleScreenShare=async()=>{
    if(screenSharing){screenStreamRef.current?.getTracks().forEach(track=>track.stop());screenStreamRef.current=null;setScreenSharing(false);setCollaborationMessage('已停止共享屏幕。');return;}
    setScreenSharing(true);setCollaborationMessage('当前原型环境已模拟开始共享屏幕。');
  };

  const inviteTech=(memberId:string)=>{
    const wasInvited=invitedTechIds.includes(memberId);
    setInvitedTechIds(current=>wasInvited?current.filter(id=>id!==memberId):[...current,memberId]);
    const member=activeMembers.find(item=>item.id===memberId);setCollaborationMessage(member?`已${wasInvited?'取消邀请':'邀请'} ${member.name} 作为面试技术协助。`:'');
  };

  const closeRoomNow=()=>{stream?.getTracks().forEach(track=>track.stop());screenStreamRef.current?.getTracks().forEach(track=>track.stop());onLeave?.();onClose?.();};

  const markWaitingForFeedback=(entry:InterviewEvaluation)=>{
    const due=new Date(Date.now()+pendingDays*24*60*60*1000).toISOString();
    syncInterviewRecord(entry,'feedback-pending','none',{feedbackRequired:true,feedbackDueAt:due,feedbackConfirmedAt:undefined,candidateNotificationStatus:'none'});
  };

  const leaveRoom=async()=>{
    if(isPersonalMeeting||role==='candidate'){closeRoomNow();return;}
    if(isAiInterview){if(!aiFinished||!evaluation?.aiReportGeneratedAt)await finishAiInterview();closeRoomNow();return;}
    if(!canHumanEvaluate){closeRoomNow();return;}
    setReportLoading(true);const entry=await generateAiReportAfterFinish();if(entry)markWaitingForFeedback(entry);setReportLoading(false);setFeedbackReminder(true);setExpandedPanel('evaluation');
  };

  const confirmHumanFeedback=()=>{
    if(!event?.id||!evaluation||!canHumanEvaluate||!humanResult)return;
    const now=new Date().toISOString();const hasHumanText=Boolean(humanText.trim());
    const score=clamp(Math.round(processScore*0.7+evaluation.aiScore*0.3),0,100);
    const resultText=humanResult==='passed'?'通过':'不通过';
    const combinedText=hasHumanText
      ? `本轮面试官已确认结果：${resultText}。人工评价：${humanText.trim()} AI 面试总结作为辅助证据。`
      : `本轮面试官已确认结果：${resultText}。本轮未填写人工评价文字，采用 AI 面试总结作为评价正文；最终结果由本轮面试官确认。`;
    const entry:InterviewEvaluation={...evaluation,humanScore:processScore,humanResult,humanEvaluation:humanText.trim()||undefined,humanConfirmed:true,humanConfirmedAt:now,processScore,processNotes:processNotes.trim()||undefined,combinedScore:score,combinedEvaluation:combinedText,updatedAt:now};
    const current=readStorage<InterviewEvaluation[]>(INTERVIEW_EVALUATIONS_STORAGE_KEY,[]);writeStorage(INTERVIEW_EVALUATIONS_STORAGE_KEY,[entry,...current.filter(item=>item.eventId!==event.id)]);setEvaluation(entry);
    syncInterviewRecord(entry,'completed',humanResult,{feedbackRequired:false,feedbackDueAt:undefined,feedbackConfirmedAt:now,candidateNotificationStatus:'pending'});
    setFeedbackReminder(false);closeRoomNow();
  };

  const leaveFeedbackForLater=()=>{
    setFeedbackReminder(false);closeRoomNow();
  };

  if(event?.meetingMode==='offline')return <div className="fixed inset-0 z-[220] flex items-center justify-center bg-slate-950/60 p-4"><section className="w-full max-w-xl rounded-3xl bg-white p-7 text-center text-slate-800 shadow-2xl"><p className="text-sm font-black text-amber-700">线下面试</p><h2 className="mt-2 text-xl font-black">本场面试不使用在线视频间</h2><p className="mt-3 text-sm text-slate-500">{event.date} {event.startTime}-{event.endTime}</p><div className="mt-4 rounded-2xl bg-amber-50 p-4 text-left"><p className="text-xs text-amber-600">面试地址</p><p className="mt-1 text-base font-bold text-amber-900">{event.offlineAddress||event.location||'地址待确认'}</p></div>{event.attachments?.length?<div className="mt-4 rounded-2xl border border-slate-200 p-4 text-left"><p className="text-xs font-bold text-slate-600">面试附件</p>{event.attachments.map(item=><div key={item.id} className="mt-2 flex items-center gap-2 text-sm text-slate-600"><Paperclip className="h-4 w-4"/>{item.name}</div>)}</div>:null}<button onClick={onClose||onLeave} className="mt-5 rounded-xl bg-slate-950 px-5 py-2.5 text-sm font-bold text-white">返回</button></section></div>;

  if(step==='device')return <div className="fixed inset-0 z-[220] bg-slate-950/70 p-4 backdrop-blur-sm"><div className="mx-auto flex h-full max-w-6xl items-center justify-center"><section className="w-full max-w-4xl overflow-hidden rounded-3xl bg-white shadow-2xl"><header className="flex items-center justify-between border-b border-slate-200 px-6 py-4"><div className="flex items-center gap-3">{onClose&&<button onClick={onClose} className="rounded-xl p-2 text-slate-400 hover:bg-slate-100"><ArrowLeft className="h-4 w-4"/></button>}<div><h2 className="text-sm font-black text-slate-950">{isPersonalMeeting?'进入会议前':'进入面试前'} · 设备检测</h2><p className="mt-0.5 text-sm text-slate-400">{title} · {event?.date||'面试当天'} {event?.startTime||''}</p></div></div><span className="rounded-full bg-emerald-50 px-3 py-1 text-sm font-bold text-emerald-700">链接已验证</span></header><div className="grid grid-cols-1 gap-5 p-6 md:grid-cols-[1.35fr_0.9fr]"><div className="relative flex min-h-[330px] items-center justify-center overflow-hidden rounded-2xl bg-slate-950">{stream&&cameraOn?<video ref={localVideoRef} autoPlay muted playsInline className="h-full w-full object-cover"/>:<div className="text-center text-slate-400"><div className="mx-auto flex h-16 w-16 items-center justify-center rounded-full bg-slate-800 text-xl font-black text-white">{candidateName.slice(0,1)}</div><p className="mt-3 text-xs font-semibold">摄像头预览</p></div>}<div className="absolute bottom-4 left-1/2 flex -translate-x-1/2 gap-2 rounded-2xl bg-black/50 p-2"><button onClick={()=>setMicOn(value=>!value)} className={`rounded-xl p-3 ${micOn?'bg-white text-slate-900':'bg-rose-500 text-white'}`}>{micOn?<Mic className="h-4 w-4"/>:<MicOff className="h-4 w-4"/>}</button><button onClick={()=>setCameraOn(value=>!value)} className={`rounded-xl p-3 ${cameraOn?'bg-white text-slate-900':'bg-rose-500 text-white'}`}>{cameraOn?<Camera className="h-4 w-4"/>:<CameraOff className="h-4 w-4"/>}</button></div></div><div className="space-y-3">{[{label:'麦克风',ok:deviceStatus==='ok'&&micOn},{label:'摄像头',ok:deviceStatus==='ok'&&cameraOn},{label:'网络连接',ok:true}].map(item=><div key={item.label} className="flex items-center gap-3 rounded-2xl border border-slate-200 p-3.5"><span className={`flex h-9 w-9 items-center justify-center rounded-xl ${item.ok?'bg-emerald-50 text-emerald-600':'bg-slate-100 text-slate-400'}`}>{item.ok?<CheckCircle2 className="h-4 w-4"/>:<RefreshCw className="h-4 w-4"/>}</span><p className="text-sm font-bold text-slate-800">{item.label}</p></div>)}{deviceStatus==='blocked'&&<div className="rounded-xl bg-amber-50 p-3 text-sm text-amber-700">浏览器未授权摄像头/麦克风，原型环境仍可继续查看面试流程。</div>}<button onClick={testDevices} disabled={testing} className="h-10 w-full rounded-xl border border-blue-200 bg-blue-50 text-sm font-bold text-blue-700"><Video className="mr-2 inline h-4 w-4"/>{testing?'正在检测设备...':'设备测试'}</button><button onClick={()=>setStep('room')} className="h-11 w-full rounded-xl bg-blue-600 text-sm font-bold text-white"><ShieldCheck className="mr-2 inline h-4 w-4"/>确认设备并进入{isPersonalMeeting?'会议':'面试间'}</button></div></div></section></div></div>;

  if(isAiInterview&&!isPersonalMeeting&&role==='candidate')return <div className="fixed inset-0 z-[220] bg-[#F4F6F8] p-4 text-slate-900"><div className="mx-auto flex h-full max-w-[1480px] flex-col">
    <header className="flex items-center justify-between py-2"><div><p className="text-sm font-black">AI 面试 · {event?.positionTitle||candidate?.position}</p><p className="mt-1 text-xs text-slate-400">请保持摄像头和麦克风开启，按照 AI 面试官的语音提示完成回答</p></div><span className="rounded-full bg-violet-100 px-3 py-1.5 text-xs font-black text-violet-700">AI 面试进行中</span></header>
    <main className="grid min-h-0 flex-1 grid-cols-1 gap-4 lg:grid-cols-2">
      <section className="relative flex min-h-[300px] items-center justify-center overflow-hidden rounded-3xl border border-violet-100 bg-white shadow-sm"><div className="text-center"><div className="mx-auto flex h-28 w-28 items-center justify-center rounded-full bg-violet-600 text-white shadow-lg shadow-violet-200"><Bot className="h-12 w-12"/></div><p className="mt-5 text-lg font-black">世纪云猎 AI 面试官</p><p className="mt-2 inline-flex items-center gap-2 rounded-full bg-violet-50 px-3 py-1.5 text-xs font-bold text-violet-700"><span className="h-2 w-2 animate-pulse rounded-full bg-violet-500"/>正在提问，请认真作答</p></div><span className="absolute left-5 top-5 rounded-full bg-slate-950/80 px-3 py-1.5 text-xs font-bold text-white">AI 面试官</span></section>
      <section className="relative flex min-h-[300px] items-center justify-center overflow-hidden rounded-3xl bg-slate-950 shadow-sm">{stream&&cameraOn?<video ref={localVideoRef} autoPlay muted playsInline className="h-full w-full object-cover"/>:<div className="text-center text-slate-300"><div className="mx-auto flex h-24 w-24 items-center justify-center rounded-full bg-slate-800 text-3xl font-black text-white">{candidateName.slice(0,1)}</div><p className="mt-4 text-base font-black text-white">{candidateName}</p><p className="mt-1 text-xs text-slate-400">{cameraOn?'候选人画面等待连接':'摄像头已关闭'}</p></div>}<span className="absolute left-5 top-5 rounded-full bg-black/55 px-3 py-1.5 text-xs font-bold text-white">候选人 · {candidateName}</span><span className="absolute bottom-5 right-5 inline-flex items-center gap-2 rounded-full bg-black/55 px-3 py-1.5 text-xs font-bold text-emerald-300"><span className="h-2 w-2 rounded-full bg-emerald-400"/>连接正常</span></section>
    </main>
    <footer className="flex items-center justify-center gap-2 py-3"><button onClick={()=>setMicOn(value=>!value)} title={micOn?'关闭麦克风':'打开麦克风'} className={`rounded-2xl p-3.5 ${micOn?'bg-white text-slate-700 shadow-sm':'bg-rose-500 text-white'}`}>{micOn?<Mic className="h-4 w-4"/>:<MicOff className="h-4 w-4"/>}</button><button onClick={()=>setCameraOn(value=>!value)} title={cameraOn?'关闭摄像头':'打开摄像头'} className={`rounded-2xl p-3.5 ${cameraOn?'bg-white text-slate-700 shadow-sm':'bg-rose-500 text-white'}`}>{cameraOn?<Camera className="h-4 w-4"/>:<CameraOff className="h-4 w-4"/>}</button><button onClick={()=>void toggleScreenShare()} title="共享屏幕" className={`rounded-2xl p-3.5 ${screenSharing?'bg-blue-600 text-white':'bg-white text-slate-700 shadow-sm'}`}><MonitorUp className="h-4 w-4"/></button><button onClick={()=>void leaveRoom()} className="inline-flex items-center gap-2 rounded-2xl bg-rose-500 px-5 py-3.5 text-sm font-bold text-white"><PhoneOff className="h-4 w-4"/>离开面试</button></footer>
  </div></div>;

  if(isAiInterview&&!isPersonalMeeting&&role==='hr')return <div className="fixed inset-0 z-[220] bg-[#F4F6F8] p-4 text-slate-900"><div className="mx-auto flex h-full max-w-[1540px] flex-col">
    <header className="flex flex-wrap items-center justify-between gap-3 py-2"><div><div className="flex items-center gap-2"><p className="text-sm font-black">HR 观察视角 · AI 面试</p><span className="rounded-full bg-blue-50 px-2 py-1 text-[10px] font-black text-blue-700">只读查看</span></div><p className="mt-1 text-xs text-slate-400">{candidateName} · {event?.positionTitle||candidate?.position} · {event?.date} {event?.startTime}-{event?.endTime}</p></div><div className="flex items-center gap-2"><span className="inline-flex items-center gap-2 rounded-full bg-emerald-50 px-3 py-1.5 text-xs font-black text-emerald-700"><span className="h-2 w-2 animate-pulse rounded-full bg-emerald-500"/>面试进行中</span><button onClick={closeRoomNow} className="rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-bold text-slate-600">退出观察</button></div></header>
    <main className="grid min-h-0 flex-1 grid-cols-1 gap-4 xl:grid-cols-[minmax(0,1.55fr)_minmax(400px,0.85fr)]">
      <section className="grid min-h-0 grid-cols-1 gap-4 lg:grid-cols-2"><div className="relative flex min-h-[280px] items-center justify-center rounded-3xl border border-violet-100 bg-white shadow-sm"><div className="text-center"><div className="mx-auto flex h-24 w-24 items-center justify-center rounded-full bg-violet-600 text-white"><Bot className="h-10 w-10"/></div><p className="mt-4 text-base font-black">世纪云猎 AI 面试官</p><p className="mt-2 text-xs font-bold text-violet-600">正在进行个人贡献核验</p></div><span className="absolute left-4 top-4 rounded-full bg-violet-50 px-3 py-1 text-xs font-black text-violet-700">AI 面试官</span></div><div className="relative flex min-h-[280px] items-center justify-center overflow-hidden rounded-3xl bg-slate-950 shadow-sm">{stream&&cameraOn?<video ref={localVideoRef} autoPlay muted playsInline className="h-full w-full object-cover"/>:<div className="text-center"><div className="mx-auto flex h-24 w-24 items-center justify-center rounded-full bg-slate-800 text-3xl font-black text-white">{candidateName.slice(0,1)}</div><p className="mt-4 text-base font-black text-white">{candidateName}</p><p className="mt-1 text-xs text-slate-400">候选人画面 · 演示数据</p></div>}<span className="absolute left-4 top-4 rounded-full bg-black/55 px-3 py-1 text-xs font-black text-white">候选人 · {candidateName}</span></div></section>
      <aside className="min-h-0 overflow-auto rounded-3xl border border-slate-200 bg-white p-5 shadow-sm"><div className="flex items-center justify-between"><div><h3 className="text-base font-black">AI 面试过程数据</h3><p className="mt-1 text-xs text-slate-400">HR 可实时查看进度，不影响候选人作答</p></div><span className="rounded-full bg-violet-50 px-3 py-1 text-xs font-black text-violet-700">第 4 / 5 题</span></div>
        <div className="mt-4 grid grid-cols-3 gap-2"><div className="rounded-2xl bg-blue-50 p-3"><p className="text-[10px] font-bold text-blue-500">已进行</p><p className="mt-1 text-lg font-black text-blue-800">18:42</p></div><div className="rounded-2xl bg-emerald-50 p-3"><p className="text-[10px] font-bold text-emerald-600">有效回答</p><p className="mt-1 text-lg font-black text-emerald-800">3 条</p></div><div className="rounded-2xl bg-amber-50 p-3"><p className="text-[10px] font-bold text-amber-600">待核验项</p><p className="mt-1 text-lg font-black text-amber-800">2 项</p></div></div>
        <div className="mt-5 space-y-2">{HR_AI_PROCESS_DEMO.map((item,index)=><div key={item.title} className="grid grid-cols-[62px_1fr_auto] items-start gap-3 rounded-2xl border border-slate-100 bg-slate-50/70 p-3"><span className="text-[10px] font-bold text-slate-400">{item.time}</span><div><p className="text-xs font-black text-slate-900">{index+1}. {item.title}</p><p className="mt-1 text-[11px] leading-5 text-slate-500">{item.detail}</p></div><span className={`rounded-full px-2 py-1 text-[10px] font-black ${item.status==='已完成'?'bg-emerald-50 text-emerald-700':item.status==='进行中'?'bg-blue-50 text-blue-700':'bg-slate-100 text-slate-500'}`}>{item.status}</span></div>)}</div>
        <div className="mt-5 rounded-2xl border border-violet-100 bg-violet-50/60 p-4"><p className="text-xs font-black text-violet-800">当前识别信号</p><div className="mt-3 flex flex-wrap gap-2">{['项目经历匹配','表达结构清晰','量化结果已识别','个人贡献待核验'].map((item,index)=><span key={item} className={`rounded-lg bg-white px-2.5 py-1.5 text-[11px] font-bold ${index===3?'text-amber-700':'text-violet-700'}`}>{item}</span>)}</div></div>
      </aside>
    </main>
  </div></div>;

  if(isAiInterview&&!isPersonalMeeting&&role==='business')return <div className="fixed inset-0 z-[220] flex items-center justify-center bg-slate-950/70 p-4"><section className="w-full max-w-lg rounded-3xl bg-white p-7 text-center text-slate-800 shadow-2xl"><LockKeyhole className="mx-auto h-10 w-10 text-amber-500"/><h2 className="mt-4 text-xl font-black">业务账号无权进入 AI 面试房间</h2><p className="mt-3 text-sm leading-6 text-slate-500">AI 面试仅允许候选人使用本人邀请入场，或由 HR 使用只读 observer token 观察。业务账号不会获得房间 token。</p><button onClick={onClose||onLeave} className="mt-5 rounded-xl bg-slate-950 px-5 py-2.5 text-sm font-bold text-white">返回业务工作台</button></section></div>;

  if(isAiInterview&&!isPersonalMeeting)return <div className={`interview-room-theme fixed inset-0 z-[220] p-4 interview-room-light bg-[#F4F6F8] text-slate-900`}><div className="mx-auto flex h-full max-w-[1480px] flex-col"><header className="flex items-center justify-between py-2"><div><p className="text-xs font-black">AI 面试官 · {round}</p><p className="mt-1 text-sm text-slate-400">{event?.positionTitle||candidate?.position}</p></div><span className="rounded-full bg-violet-500/15 px-3 py-1 text-sm font-bold text-violet-300">{aiFinished?'AI 面试已结束':'AI 面试进行中'}</span></header><main className="grid min-h-0 flex-1 grid-cols-1 gap-3 lg:grid-cols-[0.8fr_1.2fr_0.95fr]"><section className="relative flex min-h-[300px] items-center justify-center rounded-2xl border border-white/10 bg-[#171b21]"><div className="text-center"><div className="mx-auto flex h-24 w-24 items-center justify-center rounded-full bg-violet-600"><Bot className="h-10 w-10"/></div><p className="mt-3 text-sm font-black">世纪云猎 AI 面试官</p><p className="mt-1 text-sm text-slate-400">当前第 {Math.min(aiQuestionIndex+1,AI_QUESTIONS.length)} / {AI_QUESTIONS.length} 题</p></div></section><section className="flex min-h-0 flex-col rounded-2xl border border-white/10 bg-[#171b21] p-4"><div className="flex items-center justify-between"><p className="text-sm font-black">面试实时记录</p></div><div className="mt-3 min-h-0 flex-1 space-y-2 overflow-auto">{aiTranscript.map((message,index)=><div key={index} className={`rounded-xl p-3 text-sm leading-5 ${message.role==='ai'?'bg-violet-500/10 text-violet-100':'bg-white/5 text-slate-300'}`}><b className="mr-2">{message.role==='ai'?'AI：':'候选人：'}</b>{message.text}</div>)}</div><div className="mt-3 flex gap-2"><textarea disabled={aiFinished} value={aiAnswer} onChange={e=>setAiAnswer(e.target.value)} placeholder={aiFinished?'面试已结束':'输入实时记录（原型用于模拟语音转写）'} rows={2} className="min-w-0 flex-1 resize-none rounded-xl border border-white/10 bg-white/5 p-2.5 text-sm outline-none"/><button disabled={!aiAnswer.trim()||aiFinished||aiReplyLoading} onClick={submitAiAnswer} className="rounded-xl bg-violet-600 px-4 text-sm font-bold disabled:opacity-40">{aiReplyLoading?'AI思考中...':'提交回答'}</button></div></section><aside className="min-h-0 space-y-2 overflow-auto rounded-2xl border border-white/10 bg-[#171b21] p-4"><div className="rounded-xl bg-white/5 p-3"><p className="text-xs text-slate-400">过程记录</p><p className="mt-1 text-sm font-black">{aiTranscript.filter(item=>item.role==='candidate').length} 条回答</p></div>{role!=='candidate'&&<PanelCard title="AI提示词" icon={<Sparkles className="h-3.5 w-3.5"/>} active={expandedPanel==='assistant'} onToggle={()=>setExpandedPanel(expandedPanel==='assistant'?null:'assistant')} badge={`频率 ${frequency}/5`}><div className="space-y-3"><div><p className="mb-1.5 text-xs font-bold text-slate-300">追问频率</p><FrequencyButtons value={frequency} onChange={setFrequency} dark={false}/></div><textarea value={prompt} onChange={e=>setPrompt(e.target.value)} rows={7} className="w-full resize-none rounded-xl border border-white/10 bg-black/10 p-2.5 text-xs leading-4 outline-none"/><div className="grid grid-cols-[1fr_auto] gap-2"><input value={templateName} onChange={e=>setTemplateName(e.target.value)} className="rounded-xl border border-white/10 bg-white/5 px-3 text-xs outline-none"/><button onClick={saveTemplate} className="inline-flex items-center gap-1 rounded-xl bg-violet-600 px-3 py-2 text-xs font-bold"><Save className="h-3 w-3"/>存模板</button></div>{templates.length>0&&<div className="flex flex-wrap gap-1">{templates.slice(0,6).map(template=><button key={template.id} onClick={()=>{setPrompt(template.prompt);setFrequency(template.frequency);}} className="rounded-lg bg-white/5 px-2 py-1 text-sm text-slate-300">{template.name}</button>)}</div>}</div></PanelCard>}{evaluation?.aiReportGeneratedAt&&<div className="rounded-xl border border-emerald-500/20 bg-emerald-500/10 p-3 text-sm leading-5 text-emerald-100"><b>AI 面试报告：</b>{evaluation.aiEvaluation}</div>}<button disabled={reportLoading||Boolean(evaluation?.aiReportGeneratedAt)} onClick={()=>void finishAiInterview()} className="w-full rounded-xl bg-violet-600 py-2.5 text-sm font-bold disabled:opacity-50">{reportLoading?'生成报告中...':evaluation?.aiReportGeneratedAt?'AI 报告已生成':'结束并生成报告'}</button></aside></main><footer className="flex items-center justify-center gap-2 py-3"><button onClick={()=>setMicOn(value=>!value)} className={`rounded-2xl p-3.5 ${micOn?'bg-white/10':'bg-rose-500'}`}>{micOn?<Mic className="h-4 w-4"/>:<MicOff className="h-4 w-4"/>}</button><button onClick={()=>setCameraOn(value=>!value)} className={`rounded-2xl p-3.5 ${cameraOn?'bg-white/10':'bg-rose-500'}`}>{cameraOn?<Camera className="h-4 w-4"/>:<CameraOff className="h-4 w-4"/>}</button><button onClick={()=>void toggleScreenShare()} className={`rounded-2xl p-3.5 ${screenSharing?'bg-blue-600':'bg-white/10'}`} title="共享屏幕"><MonitorUp className="h-4 w-4"/></button><button disabled={reportLoading} onClick={()=>void leaveRoom()} className="inline-flex items-center gap-2 rounded-2xl bg-rose-500 px-5 py-3.5 text-sm font-bold disabled:opacity-50"><PhoneOff className="h-4 w-4"/>{reportLoading?'正在生成报告...':'离开面试'}</button></footer></div></div>;

  const panelLabel:Record<PanelKey,string>={resume:'简历',assistant:'AI提问',collaboration:'协作',evaluation:'评价'};
  const panelIcon:Record<PanelKey,React.ReactNode>={resume:<FileText className="h-4 w-4"/>,assistant:<Lightbulb className="h-4 w-4"/>,collaboration:<UserRoundCog className="h-4 w-4"/>,evaluation:<Sparkles className="h-4 w-4"/>};
  const openPanel=(key:PanelKey)=>{if(expandedPanel===key&&!workspaceCollapsed)setWorkspaceCollapsed(true);else{setExpandedPanel(key);setWorkspaceCollapsed(false);}};
  const isGroupInterview=roomCandidateNames.length>1||roomInterviewers.length>1||event?.interviewFormat==='group';
  const videoColumns=isGroupInterview?'grid-cols-2 xl:grid-cols-3':videoLayout==='candidate'?'grid-cols-[1.7fr_0.65fr]':videoLayout==='interviewer'?'grid-cols-[0.65fr_1.7fr]':'grid-cols-2';

  return <div className={`interview-room-theme fixed inset-0 z-[220] p-3 interview-room-light bg-[#F4F6F8] text-slate-900`}><div className="mx-auto flex h-full max-w-[1680px] flex-col">
    <header className="flex items-center justify-between gap-3 py-2"><div><div className="flex items-center gap-2"><p className="text-xs font-black">{isGroupInterview?'多人面试间':title} · {candidateName}</p>{isGroupInterview&&<span className="rounded-full bg-blue-50 px-2 py-1 text-xs font-black text-blue-700">{roomCandidateNames.length} 位候选人 · {Math.max(1,roomInterviewers.length)} 位面试官</span>}</div><p className="mt-1 text-sm text-slate-400">{event?.positionTitle||candidate?.position||event?.title} · {round} · {event?.date} {event?.startTime}-{event?.endTime}</p></div><div className="flex items-center gap-2"><span className="rounded-full bg-emerald-500/10 px-3 py-1 text-xs font-bold text-emerald-300">实时记录开启</span>{screenSharing&&<span className="rounded-full bg-blue-500/10 px-3 py-1 text-xs font-bold text-blue-300"><MonitorUp className="mr-1 inline h-3 w-3"/>正在共享屏幕</span>}</div></header>
    <main className="flex min-h-0 flex-1 gap-3">
      <section className="relative min-w-0 flex-1 overflow-hidden rounded-2xl border border-white/10 bg-[#171b21]">
        <div className="absolute left-3 top-3 z-10 flex items-center gap-1 rounded-xl bg-black/40 p-1 backdrop-blur"><button onClick={()=>setVideoLayout('balanced')} className={`rounded-lg px-2 py-1 text-sm font-bold ${videoLayout==='balanced'?'bg-white text-slate-900':'text-slate-300'}`}>均分</button><button onClick={()=>setVideoLayout('candidate')} className={`rounded-lg px-2 py-1 text-sm font-bold ${videoLayout==='candidate'?'bg-white text-slate-900':'text-slate-300'}`}>候选人</button><button onClick={()=>setVideoLayout('interviewer')} className={`rounded-lg px-2 py-1 text-sm font-bold ${videoLayout==='interviewer'?'bg-white text-slate-900':'text-slate-300'}`}>面试官</button></div>
        {!compactCandidateOnly&&<button onClick={()=>setWorkspaceCollapsed(v=>!v)} className="absolute right-3 top-3 z-10 rounded-xl bg-black/40 p-2 text-slate-300 backdrop-blur" title={workspaceCollapsed?'展开辅助区':'收起辅助区'}>{workspaceCollapsed?<ChevronLeft className="h-4 w-4"/>:<ChevronRight className="h-4 w-4"/>}</button>}
        <div className={`grid h-full w-full gap-2 overflow-auto p-3 pt-12 ${videoColumns}`}>{roomCandidateNames.map((name,index)=>{const item=roomCandidates[index];const active=item?.id===candidate?.id;return <button type="button" key={`candidate-${name}-${index}`} onClick={()=>item&&setActiveCandidateId(item.id)} className={`relative flex min-h-52 items-center justify-center rounded-xl bg-[#0d1117] text-white transition ${active&&isGroupInterview?'ring-2 ring-blue-500':''}`}><div className="text-center"><div className="mx-auto flex h-20 w-20 items-center justify-center rounded-full bg-slate-700 text-2xl font-black">{name.slice(0,1)}</div><p className="mt-3 text-sm font-black">{name}</p><p className="mt-1 text-xs text-slate-400">候选人 {index+1}{active&&isGroupInterview?' · 当前评价对象':''}</p></div></button>})}{(roomInterviewers.length?roomInterviewers:[{id:'interviewer',name:interviewerLabel} as any]).map((member:any,index:number)=><div key={`interviewer-${member.id||index}`} className="relative flex min-h-52 items-center justify-center rounded-xl bg-[#0d1117]"><div className="text-center"><div className="mx-auto flex h-20 w-20 items-center justify-center rounded-full bg-blue-600 text-2xl font-black">{member.name.slice(0,1)}</div><p className="mt-3 text-sm font-black">{member.name}</p><p className="mt-1 text-xs text-slate-400">{role==='candidate'?'面试官':index===0?'主面试官':'协同面试官'}</p></div></div>)}</div>
      </section>
      {!compactCandidateOnly&&!isPersonalMeeting&&<aside className="flex min-h-0 shrink-0 overflow-hidden rounded-2xl border border-white/10 bg-[#171b21] transition-all" style={{width:workspaceCollapsed?'58px':'430px'}}>
        {!workspaceCollapsed&&<div className="min-w-0 flex-1 overflow-auto p-3">
          <div className="mb-3 flex items-center justify-between"><div><p className="text-sm font-black">{expandedPanel?panelLabel[expandedPanel]:'AI辅助'}</p></div><button onClick={()=>setWorkspaceCollapsed(true)} className="rounded-lg bg-white/5 p-1.5 text-slate-400"><ChevronRight className="h-3.5 w-3.5"/></button></div>
          {expandedPanel==='resume'&&<div className="space-y-3">{candidate?<CandidateResumePanel candidate={candidate} compact/>:<div className="rounded-xl bg-white/5 p-4 text-sm text-slate-400">暂无候选人简历数据</div>}{candidate&&<div className="rounded-xl border border-violet-500/20 bg-violet-500/10 p-3"><div className="flex items-center justify-between"><div><p className="text-sm font-black text-violet-100">AI简历评价</p></div><span className="text-2xl font-black text-violet-200">{candidate.aiResumeScore||candidate.matchScore}</span></div><p className="mt-3 text-xs leading-6 text-violet-100/90">{candidate.aiSummary||candidate.aiEvaluation?.recommendationReasons?.join('；')||'AI已完成岗位匹配分析。'}</p>{candidate.aiRisks?.length?<div className="mt-3 rounded-lg bg-black/10 p-2 text-xs leading-5 text-amber-100"><b>风险关注：</b>{candidate.aiRisks.slice(0,3).join('；')}</div>:null}</div>}{event?.attachments?.length?<div className="rounded-xl bg-white/5 p-3"><p className="text-xs font-bold text-white">本场面试附件</p><div className="mt-2 space-y-1">{event.attachments.map(item=><button key={item.id} type="button" className="flex w-full items-center gap-2 rounded-lg bg-black/10 px-2 py-2 text-left text-xs text-slate-300"><Paperclip className="h-3.5 w-3.5"/><span className="truncate">{item.name}</span></button>)}</div></div>:null}{event?.note?<div className="rounded-xl border border-amber-500/20 bg-amber-500/10 p-3 text-xs leading-5 text-amber-100"><b>内部备注：</b>{event.note}</div>:null}</div>}
          {expandedPanel==='assistant'&&<div className="space-y-3"><div className="rounded-xl border border-indigo-400/20 bg-indigo-400/10 p-3"><div className="flex items-center justify-between gap-3"><b className="text-sm text-indigo-100">提醒频率</b><span className="text-xs font-bold text-indigo-200">{frequency}/5</span></div><div className="mt-2"><FrequencyButtons value={frequency} onChange={setFrequency} dark={false}/></div></div><div className="rounded-xl border border-blue-400/20 bg-blue-400/10 p-3"><div className="flex items-center justify-between"><b className="text-sm text-blue-100">预设问题</b><span className="rounded-full bg-white/10 px-2 py-1 text-xs font-bold text-blue-100">{preparedQuestions.length}</span></div><div className="mt-2 space-y-2">{preparedQuestions.map((question,index)=><button key={`${index}-${question}`} onClick={()=>{setLatestAnswer(question);setQuestionMode('followup');}} className="w-full rounded-lg border border-white/10 bg-black/10 px-3 py-2 text-left text-xs leading-5 text-slate-200 hover:border-blue-400/40 hover:bg-blue-500/10"><b className="mr-2 text-blue-300">Q{index+1}</b>{question}</button>)}</div></div><div className="rounded-xl border border-amber-400/20 bg-amber-400/10 p-3 text-sm leading-5 text-amber-100"><div className="flex items-center justify-between gap-2"><b>AI建议</b><span className="rounded-full bg-white/10 px-2 py-0.5 text-xs">实时</span></div><p className="mt-2 whitespace-pre-line">{aiHint}</p></div><div className="rounded-xl bg-black/15 p-3"><div className="flex items-center justify-between"><p className="text-xs font-bold text-slate-300">实时记录</p><span className="text-xs text-slate-500">{humanTranscript.filter(item=>item.role==='candidate').length} 条</span></div><div className="mt-2 max-h-36 space-y-1 overflow-auto">{humanTranscript.slice(-8).map((item,index)=><div key={`${item.at}-${index}`} className={`rounded-lg p-2 text-xs leading-4 ${item.role==='candidate'?'bg-white/5 text-slate-300':'bg-indigo-500/10 text-indigo-200'}`}><b>{item.role==='candidate'?'候选人：':'AI：'}</b>{item.text}</div>)}</div><textarea value={latestAnswer} onChange={e=>setLatestAnswer(e.target.value)} rows={2} placeholder="候选人最新回答" className="mt-2 w-full resize-none rounded-lg border border-white/10 bg-white/5 p-2 text-xs outline-none"/><div className="mt-2 grid grid-cols-3 gap-2">{([['followup','追问'],['deep','深究'],['resume','简历提问'],['competency','岗位能力'],['risk','风险核验']] as const).map(([value,label])=><button key={value} onClick={()=>{setQuestionMode(value);void requestAssistant(latestAnswer,value);}} disabled={assistantLoading} className={`rounded-lg border px-2 py-2 text-xs font-bold ${questionMode===value?'border-blue-400 bg-blue-600 text-white':'border-white/10 bg-white/5 text-slate-300'}`}>{label}</button>)}</div></div><button onClick={()=>setPromptExpanded(v=>!v)} className="flex w-full items-center justify-between rounded-xl border border-white/10 bg-white/5 px-3 py-2 text-xs font-bold text-slate-300"><span>提示词</span>{promptExpanded?<ChevronUp className="h-3.5 w-3.5"/>:<ChevronDown className="h-3.5 w-3.5"/>}</button>{promptExpanded&&<div className="space-y-2 rounded-xl border border-white/10 bg-black/10 p-3"><textarea value={prompt} onChange={e=>setPrompt(e.target.value)} rows={4} className="w-full resize-none rounded-xl border border-white/10 bg-white/5 p-2.5 text-xs leading-4 outline-none"/><div className="grid grid-cols-[1fr_auto] gap-2"><input value={templateName} onChange={e=>setTemplateName(e.target.value)} className="rounded-xl border border-white/10 bg-white/5 px-3 text-xs outline-none"/><button onClick={saveTemplate} className="inline-flex items-center gap-1 rounded-xl bg-indigo-600 px-3 py-2 text-xs font-bold"><Save className="h-3 w-3"/>保存</button></div>{templates.length>0&&<div className="flex flex-wrap gap-1">{templates.slice(0,5).map(template=><button key={template.id} onClick={()=>{setPrompt(template.prompt);setFrequency(template.frequency);}} className="rounded-lg bg-white/5 px-2 py-1 text-xs text-slate-300">{template.name}</button>)}</div>}</div>}</div>}
                    {expandedPanel==='collaboration'&&<div className="space-y-3"><button onClick={()=>void toggleScreenShare()} className={`inline-flex w-full items-center justify-center gap-2 rounded-xl py-2.5 text-xs font-bold ${screenSharing?'bg-blue-600 text-white':'bg-white/10 text-slate-200'}`}><MonitorUp className="h-3.5 w-3.5"/>{screenSharing?'停止共享屏幕':'共享屏幕'}</button><div><p className="text-xs font-bold text-slate-300">技术协作</p><input value={techQuery} onChange={e=>setTechQuery(e.target.value)} placeholder="检索组织架构成员 / 部门 / 职位" className="mt-1.5 h-8 w-full rounded-lg border border-white/10 bg-white/5 px-2.5 text-xs outline-none"/><div className="mt-2 max-h-48 space-y-1 overflow-auto">{techMembers.slice(0,8).map(member=><button key={member.id} onClick={()=>inviteTech(member.id)} className={`flex w-full items-center justify-between rounded-lg px-2.5 py-2 text-left text-xs ${invitedTechIds.includes(member.id)?'bg-blue-500/15 text-blue-200':'bg-white/5 text-slate-300'}`}><span>{member.name} · {member.title}</span><span className="font-bold">{invitedTechIds.includes(member.id)?'已邀请':'邀请'}</span></button>)}</div></div>{collaborationMessage&&<p className="rounded-lg bg-white/5 p-2 text-sm leading-4 text-slate-300">{collaborationMessage}</p>}</div>}
          {expandedPanel==='evaluation'&&<div className="space-y-3">{!canHumanEvaluate&&<div className="rounded-lg border border-amber-400/20 bg-amber-400/10 p-2 text-xs text-amber-100">{event?.interviewStageType==='business'?'业务面试官确认本轮结果':'当前仅可查看'}</div>}<div className="grid grid-cols-2 gap-2">{([['passed','通过'],['rejected','不通过']] as const).map(([value,label])=><button key={value} disabled={!canHumanEvaluate} onClick={()=>setHumanResult(value)} className={`rounded-xl border py-2 text-xs font-black ${humanResult===value?(value==='passed'?'border-emerald-400 bg-emerald-500/20 text-emerald-200':'border-rose-400 bg-rose-500/20 text-rose-200'):'border-white/10 bg-white/5 text-slate-400'} disabled:opacity-40`}>{label}</button>)}</div><label className="flex items-center justify-between text-xs text-slate-300"><span>过程评分</span><input type="number" min={0} max={100} disabled={!canHumanEvaluate} value={processScore} onChange={e=>setProcessScore(clamp(Number(e.target.value)||0,0,100))} className="h-8 w-24 rounded-lg border border-white/10 bg-black/10 px-2 text-center text-sm font-black text-white outline-none"/></label><textarea disabled={!canHumanEvaluate} value={processNotes} onChange={e=>setProcessNotes(e.target.value)} rows={4} placeholder="面试证据 / 风险 / 备注" className="w-full resize-none rounded-xl border border-white/10 bg-black/10 p-2.5 text-xs leading-4 outline-none"/><div className="rounded-xl border border-indigo-500/20 bg-indigo-500/10 p-3 text-xs leading-5 text-indigo-100"><b>AI评价：</b>{evaluation?.aiReportGeneratedAt?evaluation.aiEvaluation:'生成中'}</div></div>}
        </div>}
        <nav className="flex w-[58px] shrink-0 flex-col items-center gap-2 border-l border-white/10 bg-black/10 p-2">{(['resume','assistant','collaboration','evaluation'] as PanelKey[]).map(key=><button key={key} onClick={()=>openPanel(key)} className={`group relative flex h-11 w-11 items-center justify-center rounded-xl transition ${expandedPanel===key&&!workspaceCollapsed?'bg-blue-600 text-white':'bg-white/5 text-slate-400 hover:bg-white/10 hover:text-white'}`} title={panelLabel[key]}>{panelIcon[key]}<span className="pointer-events-none absolute right-12 z-20 hidden whitespace-nowrap rounded-lg bg-black px-2 py-1 text-sm text-white shadow group-hover:block">{panelLabel[key]}</span></button>)}</nav>
      </aside>}
      {!compactCandidateOnly&&isPersonalMeeting&&<aside className="w-[360px] shrink-0 overflow-auto rounded-2xl border border-white/10 bg-[#171b21] p-4"><p className="text-sm font-black">会议资料</p><div className="mt-3 rounded-xl bg-white/5 p-3 text-sm leading-5 text-slate-300">{event?.note||'本次会议暂无补充说明。'}</div><div className="mt-3 space-y-1.5">{event?.attachments?.map(att=><div key={att.id} className="flex items-center gap-2 rounded-lg bg-white/5 px-2 py-1.5 text-xs"><Paperclip className="h-3 w-3"/>{att.name}</div>)}</div></aside>}
    </main>
    <footer className="flex items-center justify-center gap-2 py-3"><button onClick={()=>setMicOn(value=>!value)} className={`rounded-2xl p-3.5 ${micOn?'bg-white/10':'bg-rose-500'}`}>{micOn?<Mic className="h-4 w-4"/>:<MicOff className="h-4 w-4"/>}</button><button onClick={()=>setCameraOn(value=>!value)} className={`rounded-2xl p-3.5 ${cameraOn?'bg-white/10':'bg-rose-500'}`}>{cameraOn?<Camera className="h-4 w-4"/>:<CameraOff className="h-4 w-4"/>}</button><button onClick={()=>void toggleScreenShare()} className={`rounded-2xl p-3.5 ${screenSharing?'bg-blue-600':'bg-white/10'}`} title="共享屏幕"><MonitorUp className="h-4 w-4"/></button><button disabled={reportLoading} onClick={()=>void leaveRoom()} className="inline-flex items-center gap-2 rounded-2xl bg-rose-500 px-5 py-3.5 text-sm font-bold disabled:opacity-50"><PhoneOff className="h-4 w-4"/>{reportLoading?'生成报告中...':isPersonalMeeting?'离开会议':role==='candidate'?'离开面试':'结束面试'}</button></footer>
  </div>{feedbackReminder&&<div className="fixed inset-0 z-[240] flex items-center justify-center bg-black/70 p-4"><section className="w-full max-w-xl rounded-3xl bg-white p-6 text-slate-900 shadow-2xl"><div className="flex items-start justify-between gap-4"><div><div className="flex h-11 w-11 items-center justify-center rounded-2xl bg-violet-50 text-violet-600"><Sparkles className="h-5 w-5"/></div><h3 className="mt-3 text-base font-black">面试已结束 · 请确认本轮结果</h3></div><span className="rounded-full bg-violet-50 px-3 py-1 text-xs font-bold text-violet-700">{round} · {event?.interviewStageType==='business'?'业务面':event?.interviewStageType==='hr'?'HR面':'AI面'}</span></div><div className="mt-4 rounded-2xl border border-violet-100 bg-violet-50 p-3"><div className="flex items-center justify-between"><b className="text-sm text-violet-800">AI 面试总结</b><span className="text-xl font-black text-violet-700">{evaluation?.aiScore||aiScore}</span></div><p className="mt-2 text-sm leading-5 text-violet-800/80">{evaluation?.aiEvaluation||'AI 总结生成中...'}</p></div><div className="mt-4 grid grid-cols-2 gap-2">{([['passed','通过'],['rejected','不通过']] as const).map(([value,label])=><button key={value} onClick={()=>setHumanResult(value)} className={`rounded-xl border py-2.5 text-sm font-bold ${humanResult===value?(value==='passed'?'border-emerald-300 bg-emerald-50 text-emerald-700':'border-rose-300 bg-rose-50 text-rose-700'):'border-slate-200 bg-white text-slate-500'}`}>{label}</button>)}</div><label className="mt-3 flex items-center gap-3 text-sm text-slate-500">人工评分<input type="number" min={0} max={100} value={processScore} onChange={e=>setProcessScore(clamp(Number(e.target.value)||0,0,100))} className="h-9 w-24 rounded-xl border border-slate-200 px-3 text-center font-black"/><span>0–100</span></label><textarea value={humanText} onChange={e=>setHumanText(e.target.value)} rows={5} placeholder="最终面试评价（可选）" className="mt-3 w-full resize-none rounded-xl border border-slate-200 p-3 text-sm leading-5 outline-none"/><div className="mt-4 flex gap-2"><button onClick={leaveFeedbackForLater} className="flex-1 rounded-xl border border-slate-200 py-2.5 text-sm font-bold text-slate-600">稍后反馈</button><button disabled={!evaluation||!humanResult} onClick={confirmHumanFeedback} className="flex-1 rounded-xl bg-blue-600 py-2.5 text-sm font-bold text-white disabled:bg-slate-300">确认本轮结果</button></div></section></div>}</div>;
}
