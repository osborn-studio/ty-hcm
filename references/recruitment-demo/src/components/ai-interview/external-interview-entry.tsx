/* 招聘演示副本，已适配虚构数据与本地运行。 */
import React, { useEffect, useMemo, useState } from 'react';
import { ArrowUpRight, Bot, CalendarDays, CheckCircle2, Clock3, FileText, LockKeyhole, LogIn, Search, Settings2, Sparkles, Video, X } from 'lucide-react';
import { Candidate, JobPosition } from '../../types';
import InterviewRoom from './interview-room';
import InterviewCalendarPage from './interview-calendar-page';
import ScheduleModal from './schedule-modal';
import BookingRuleDrawer from './booking-rule-drawer';
import ResumeDetailView from '../ResumeDetailView';
import {
  BOOKING_RULES_STORAGE_KEY, BusinessCandidateGrant, BUSINESS_CANDIDATE_GRANTS_STORAGE_KEY, BUSINESS_RECOMMENDATIONS_STORAGE_KEY,
  CANDIDATE_BOOKINGS_STORAGE_KEY, EVENTS_STORAGE_KEY, INITIAL_BOOKING_RULES, INITIAL_INTERVIEW_EVENTS,
  INITIAL_BUSINESS_CANDIDATE_GRANTS,
  INTERVIEW_EVALUATIONS_STORAGE_KEY, INITIAL_INTERVIEW_RECORDS, RECORDS_STORAGE_KEY
} from './interview-data';
import { BookingRuleFormValue, BusinessRecommendation, CandidateBooking, InterviewBadCase, InterviewEvaluation, InterviewEvent, InterviewRecord, InterviewRound, InterviewStageType, NoticeChannel, ScheduleFormValue } from './interview-types';
import { readOrganization } from './organization-data';
import { collectInterviewBadCase, inferResumeRejectionSignals } from './bad-case-utils';
import { broadStageFromLabel, findCandidatePosition, getPositionFlow, getCandidateFlow, initialStageLabel, roundFromStageLabel, stageColorClass, stageTypeFromLabel } from './interview-flow-utils';
import { canonicalizeRecruitingStage, stageConfigForRuntimeLabel } from './recruiting-flow-template-utils';
import { appendInterviewProcessLog } from './interview-process-log';
import { AI_PROMPT_VERSIONS_STORAGE_KEY } from './ai-prompt-version-panel';

interface ExternalInterviewEntryProps { mode:'candidate'|'business';candidates:Candidate[];positions:JobPosition[];onExit:()=>void; }
function readStorage<T>(key:string,fallback:T):T{try{const v=localStorage.getItem(key);return v?JSON.parse(v) as T:fallback;}catch{return fallback;}}
function writeStorage<T>(key:string,value:T){localStorage.setItem(key,JSON.stringify(value));}
function fullLink(hash:string){return `${window.location.origin}${window.location.pathname}${hash}`;}
async function copyText(text:string){try{if(navigator.clipboard&&window.isSecureContext){await navigator.clipboard.writeText(text);return true;}}catch{}try{const area=document.createElement('textarea');area.value=text;area.style.position='fixed';area.style.opacity='0';document.body.appendChild(area);area.focus();area.select();const ok=document.execCommand('copy');area.remove();return ok;}catch{return false;}}
function parseHashParams(){const query=window.location.hash.split('?')[1]||'';return new URLSearchParams(query);}
function addMinutes(time:string,duration=60){const [h,m]=time.split(':').map(Number);const total=h*60+m+duration;return `${String(Math.floor(total/60)).padStart(2,'0')}:${String(total%60).padStart(2,'0')}`;}
function weekdayName(date:string){const d=new Date(`${date}T12:00:00`);return ['周日','周一','周二','周三','周四','周五','周六'][d.getDay()];}
function weekDates(){const base=new Date('2026-08-10T12:00:00');return Array.from({length:7},(_,i)=>{const d=new Date(base);d.setDate(base.getDate()+i);return `${d.getFullYear()}-${String(d.getMonth()+1).padStart(2,'0')}-${String(d.getDate()).padStart(2,'0')}`;});}
function normalize(value:string){return (value||'').replace(/[（(].*$/,'').trim();}
function findPositionId(candidate:Candidate,positions:JobPosition[]){const cp=normalize(candidate.position);return positions.find(p=>{const pp=normalize(p.title);return cp===pp||cp.includes(pp)||pp.includes(cp);})?.id||positions[0]?.id||'';}
const BUSINESS_AVAILABILITY_STORAGE_KEY='s_ai_business_availability_v1';
const BUSINESS_SESSION_STORAGE_KEY='s_ai_business_session_v1';
type BusinessAvailability=Record<string,string[]>;
const DEFAULT_BUSINESS_SLOTS=Array.from({length:20},(_,index)=>{const minutes=8*60+index*30;return `${String(Math.floor(minutes/60)).padStart(2,'0')}:${String(minutes%60).padStart(2,'0')}`;});
const DEFAULT_BUSINESS_AVAILABILITY:BusinessAvailability={周一:DEFAULT_BUSINESS_SLOTS,周二:DEFAULT_BUSINESS_SLOTS,周三:DEFAULT_BUSINESS_SLOTS,周四:DEFAULT_BUSINESS_SLOTS,周五:DEFAULT_BUSINESS_SLOTS};

type BusinessFlowStage='business_review'|'business_round2'|'offer'|'completed'|'rejected';
const BUSINESS_FLOW_META:Record<BusinessFlowStage,{label:string;cls:string}>={
  business_review:{label:'业务部门简历筛选',cls:'border-cyan-200 bg-cyan-50 text-cyan-700'},
  business_round2:{label:'业务部门面试',cls:'border-amber-200 bg-amber-50 text-amber-700'},
  offer:{label:'Offer',cls:'border-fuchsia-200 bg-fuchsia-50 text-fuchsia-700'},
  completed:{label:'已完成',cls:'border-emerald-200 bg-emerald-50 text-emerald-700'},
  rejected:{label:'已淘汰',cls:'border-rose-200 bg-rose-50 text-rose-700'}
};
function businessFlowOf(candidate:Candidate,records:InterviewRecord[],recommendations:BusinessRecommendation[],pipeline:Record<string,{stage?:string}>):BusinessFlowStage{
  const explicit=pipeline[candidate.id]?.stage;
  if(explicit==='rejected'||candidate.status==='rejected')return 'rejected';
  if(explicit==='completed'||candidate.status==='onboarded')return 'completed';
  if(explicit==='offer'||candidate.status==='offer')return 'offer';
  if(explicit==='business_round2')return 'business_round2';
  const businessRecord=[...records].filter(r=>r.candidateId===candidate.id&&(r.interviewStageType==='business'||r.interviewerRole==='业务面试官')&&r.status!=='cancelled').sort((a,b)=>(b.interviewTime||'').localeCompare(a.interviewTime||''))[0];
  if(businessRecord?.status==='completed'&&businessRecord.result==='rejected')return 'rejected';
  if(businessRecord?.status==='completed'&&businessRecord.result==='passed')return 'offer';
  if(businessRecord||recommendations.some(r=>r.candidateId===candidate.id&&['candidate-booking','scheduled','approved'].includes(r.status)))return 'business_round2';
  return 'business_review';
}

function BusinessCalendarPanel({events,setEvents,candidates,positions,onBack,onEnter,businessUserName,businessMemberId}:{events:InterviewEvent[];setEvents:React.Dispatch<React.SetStateAction<InterviewEvent[]>>;candidates:Candidate[];positions:JobPosition[];onBack:()=>void;onEnter:(event:InterviewEvent)=>void;businessUserName:string;businessMemberId:string}){
  const [rules,setRules]=useState<BookingRuleFormValue[]>(()=>readStorage(BOOKING_RULES_STORAGE_KEY,INITIAL_BOOKING_RULES));
  const [organization,setOrganization]=useState(()=>readOrganization());
  const [showSchedule,setShowSchedule]=useState(false);
  const [showRules,setShowRules]=useState(false);
  const [editingEvent,setEditingEvent]=useState<InterviewEvent|null>(null);
  const [slot,setSlot]=useState<{date:string;startTime:string;endTime:string}|null>(null);
  const [toast,setToast]=useState('');
  const businessMember=organization.members.find(member=>member.id===businessMemberId);
  const memberDepartment=organization.departments.find(department=>department.id===businessMember?.departmentId);
  const scopedDepartmentIds=new Set([businessMember?.departmentId,memberDepartment?.parentId].filter(Boolean) as string[]);
  const scopedOrganization={...organization,departments:organization.departments.filter(department=>scopedDepartmentIds.has(department.id)),members:organization.members.filter(member=>member.departmentId===businessMember?.departmentId)};
  const visibleCandidateIds=useMemo(()=>new Set(candidates.map(candidate=>candidate.id)),[candidates]);
  const visibleEvents=useMemo(()=>events.filter(event=>{if(event.type==='candidate-interview'){const ids=event.candidateIds?.length?event.candidateIds:[event.candidateId];return ids.some(id=>Boolean(id)&&visibleCandidateIds.has(id!));}return event.interviewerIds?.includes(businessMemberId)||event.participantIds?.includes(businessMemberId);}),[events,visibleCandidateIds,businessMemberId]);
  const duration=(start:string,end:string)=>{const [sh,sm]=start.split(':').map(Number),[eh,em]=end.split(':').map(Number);return Math.max(30,eh*60+em-sh*60-sm);};
  const submit=(form:ScheduleFormValue,editingId?:string)=>{
    const existing=events.find(event=>event.id===editingId)||editingEvent||undefined;
    const id=existing?.id||`business-event-${Date.now()}`;
    const isCandidate=form.scheduleType==='candidate-interview';
    const token=existing?.candidateBookingLink?.match(/token=([^&]+)/)?.[1]||`business-${Date.now().toString(36)}`;
    const candidateIds=form.candidateIds.length?form.candidateIds:[form.candidateId];
    const candidateNames=form.candidateNames.length?form.candidateNames:[form.candidateName];
    const conflict=Boolean(existing&&isCandidate&&form.interviewStageType!=='ai'&&events.some(event=>event.id!==existing.id&&event.status!=='cancelled'&&event.date===form.date&&event.startTime<form.endTime&&event.endTime>form.startTime&&event.interviewerIds?.some(interviewerId=>form.interviewerIds.includes(interviewerId))));
    const candidateMeetingLinks=Object.fromEntries(candidateIds.map((candidateId,index)=>[candidateId,`#/candidate-interview?token=${token}-${index+1}&eventId=${encodeURIComponent(id)}&candidateId=${encodeURIComponent(candidateId)}&positionId=${encodeURIComponent(form.positionId)}&interviewType=${form.interviewStageType}&round=${encodeURIComponent(form.interviewRound)}&direct=1`]));
    const candidateLink=isCandidate?candidateMeetingLinks[candidateIds[0]]:undefined;
    const next:InterviewEvent={...existing,id,type:isCandidate?'candidate-interview':'personal-reminder',title:isCandidate?(form.interviewFormat==='group'?`多人面试 · ${candidateNames.length}位候选人 · ${form.positionTitle}`:`${form.candidateName} · ${form.positionTitle}`):form.positionTitle,date:form.date,startTime:form.startTime,endTime:form.endTime,candidateId:isCandidate?candidateIds[0]:undefined,candidateName:isCandidate?candidateNames[0]:undefined,candidateIds:isCandidate?candidateIds:undefined,candidateNames:isCandidate?candidateNames:undefined,interviewFormat:isCandidate?form.interviewFormat:undefined,candidateMeetingLinks:isCandidate?candidateMeetingLinks:undefined,positionId:isCandidate?form.positionId:undefined,positionTitle:isCandidate?form.positionTitle:undefined,interviewRound:isCandidate?form.interviewRound:undefined,interviewStageType:isCandidate?form.interviewStageType:undefined,interviewer:isCandidate?(form.interviewStageType==='ai'?'AI 面试官':form.interviewer):businessUserName,interviewerIds:isCandidate?form.interviewerIds:(businessMember?[businessMember.id]:[]),participantIds:isCandidate?form.interviewerIds:form.participantIds,meetingMode:form.meetingMode,offlineAddress:form.meetingMode==='offline'?form.location:undefined,location:form.meetingMode==='offline'?`线下 · ${form.location||'地点待确认'}`:`${form.meetingTool} · 系统会议间`,meetingLink:form.meetingMode==='online'?candidateLink:undefined,candidateBookingLink:candidateLink,interviewerMeetingLink:isCandidate&&form.meetingMode==='online'?`#/business-interview?eventId=${encodeURIComponent(id)}&candidateId=${encodeURIComponent(candidateIds[0])}`:undefined,status:existing?.status||'scheduled',source:'business-created',note:form.internalNote,tag:form.tag,attachments:form.attachments,candidateNoticeChannels:form.candidateNoticeChannels,interviewerNoticeChannels:form.interviewerNoticeChannels,conflictOverride:conflict,coordinationNote:conflict?'业务部门人工改期/更换面试官时选择了冲突时间，需线下协调。':undefined,assignedBy:'business-manual'};
    const nextEvents=existing?events.map(event=>event.id===id?next:event):[...events,next];setEvents(nextEvents);writeStorage(EVENTS_STORAGE_KEY,nextEvents);window.dispatchEvent(new CustomEvent('s-ai-interview:calendar-changed'));
    if(existing&&isCandidate){
      const interviewerChanged=(existing.interviewerIds||[]).join(',')!==form.interviewerIds.join(',');
      const timeChanged=existing.date!==form.date||existing.startTime!==form.startTime||existing.endTime!==form.endTime;
      if(interviewerChanged||timeChanged){
        appendInterviewProcessLog({candidateId:form.candidateId,candidateName:form.candidateName,positionTitle:form.positionTitle,source:'manual',action:interviewerChanged?'业务部门更换面试官':'业务部门调整面试时间',reason:`业务部门人工调整${interviewerChanged?'面试官':''}${interviewerChanged&&timeChanged?'及':''}${timeChanged?'面试时间':''}。${form.notifyChanges?'已选择通知候选人、HR及相关面试官。':'暂未发送变更通知。'}`,status:conflict?'warning':'success',fromStage:form.interviewRound,toStage:form.interviewRound});
        const notices=readStorage<any[]>('s_ai_business_hr_alerts_v1',[]);
        writeStorage('s_ai_business_hr_alerts_v1',[{id:`biz-alert-${Date.now()}`,candidateId:form.candidateId,candidateName:form.candidateName,positionTitle:form.positionTitle,type:interviewerChanged?'interviewer-changed':'schedule-changed',message:`业务部门已${interviewerChanged?'更换面试官':''}${interviewerChanged&&timeChanged?'并':''}${timeChanged?'调整面试时间':''}${conflict?'，当前存在时间冲突需协调':''}`,createdAt:new Date().toISOString(),read:false},...notices]);
        window.dispatchEvent(new CustomEvent('s-ai-interview:business-alert'));
      }
    }
    if(isCandidate){
      const stored=readStorage<InterviewRecord[]>(RECORDS_STORAGE_KEY,INITIAL_INTERVIEW_RECORDS);const nextRecords=[...stored];candidateIds.forEach((candidateId,index)=>{const current=nextRecords.find(record=>record.eventId===id&&record.candidateId===candidateId)||nextRecords.find(record=>record.candidateId===candidateId&&record.interviewRound===form.interviewRound&&['candidate-confirming','scheduled','rescheduled','change-requested'].includes(record.status));const record:InterviewRecord={id:current?.id||`record-${id}-${candidateId}`,eventId:id,candidateId,candidateName:candidateNames[index]||candidates.find(item=>item.id===candidateId)?.name||'候选人',source:current?.source||(form.interviewFormat==='group'?'业务部门多人面试':'业务部门日历'),positionTitle:form.positionTitle,interviewRound:form.interviewRound,interviewer:form.interviewer,interviewerRole:form.interviewStageType==='business'?'业务面试官':form.interviewStageType==='ai'?'AI面试官':'HR',interviewTime:`${form.date} ${form.startTime}`,durationMinutes:duration(form.startTime,form.endTime),status:current?.status==='feedback-pending'?'feedback-pending':'scheduled',result:current?.result||'none',aiSummaryStatus:current?.aiSummaryStatus||'pending',interviewStageType:form.interviewStageType,feedbackRequired:false,candidateInviteLink:candidateMeetingLinks[candidateId]||candidateLink,interviewerInviteLink:next.interviewerMeetingLink};if(current)nextRecords.splice(nextRecords.findIndex(item=>item.id===current.id),1,record);else nextRecords.unshift(record);});writeStorage(RECORDS_STORAGE_KEY,nextRecords);window.dispatchEvent(new CustomEvent('s-ai-interview:records-changed'));
    }
    setShowSchedule(false);setEditingEvent(null);setSlot(null);setToast(conflict?`修改已保存：存在面试官时间冲突，已标记“需人工协调”${form.notifyChanges?'，并已通知候选人及相关人员':'；当前未发送变更通知'}`:existing?(form.notifyChanges?'修改已保存，并已通知候选人及相关人员':'修改已保存；当前未发送变更通知，可再次编辑后选择“保存并通知”'):'业务日历已同步到 HR 与候选人可预约状态。');
  };
  const saveRule=(rule:BookingRuleFormValue)=>{const next=rules.some(item=>item.id===rule.id)?rules.map(item=>item.id===rule.id?rule:item):[...rules,rule];setRules(next);writeStorage(BOOKING_RULES_STORAGE_KEY,next);window.dispatchEvent(new CustomEvent('s-ai-interview:booking-rules-changed'));setToast('业务可预约规则已保存，HR 预约面试的时间选择已立即同步。');};
  return <div className="business-portal min-h-screen bg-[#f8fafc] p-5 text-slate-800"><div className="mx-auto max-w-[1580px]"><header className="flex flex-wrap items-center justify-between gap-3 py-3"><div><h1 className="text-lg font-black text-slate-950">业务 · 面试工作台</h1><p className="mt-1 text-xs text-slate-500">仅展示 HR 授权给当前账号的候选人和相关日程；部门内与部门之间都不自动共享。</p></div><div className="inline-flex rounded-xl bg-slate-100 p-1"><button onClick={onBack} className="rounded-lg px-4 py-2 text-xs font-bold text-slate-500">候选人流程</button><button className="rounded-lg bg-white px-4 py-2 text-xs font-black text-blue-600 shadow-sm">面试日历</button></div></header><InterviewCalendarPage events={visibleEvents} positions={positions} onOpenBookingRule={()=>{setOrganization(readOrganization());setShowRules(true);}} onOpenScheduleModal={()=>setToast('业务人员不能直接新建候选人排期；请在简历页点击“简历通过并发送选时”，或联系 HR 安排。')} onOpenEvent={()=>setToast('面试时间仅可由 HR 修改或取消；原时间仍保留。')} onEnterInterview={onEnter} onEditEvent={()=>setToast('已保留原面试时间；如需调整，请联系 HR 提交协调申请。')} onDeleteEvent={()=>setToast('业务人员无权取消面试，请联系 HR 由 HR 通知所有相关账号。')}/><BookingRuleDrawer open={showRules} rules={rules} positions={positions} organization={scopedOrganization} events={events} onClose={()=>setShowRules(false)} onSave={saveRule}/>{toast&&<button onClick={()=>setToast('')} className="fixed bottom-6 right-6 z-[290] rounded-2xl bg-slate-950 px-4 py-3 text-xs font-bold text-white shadow-xl">{toast}</button>}</div></div>;
}

function CandidatePortal({candidates,positions}:Omit<ExternalInterviewEntryProps,'mode'>){
  const params=parseHashParams();
  const token=params.get('token')||'invite-demo';
  const requestedPositionId=params.get('positionId')||'';
  const requestedCandidateId=params.get('candidateId')||'';
  const recommendationId=params.get('recommendationId')||'';
  const requestedType=(params.get('interviewType') as InterviewStageType|null)||null;
  const requestedRound=(params.get('round')||'') as InterviewRound|string;
  const [events,setEvents]=useState<InterviewEvent[]>(()=>readStorage(EVENTS_STORAGE_KEY,INITIAL_INTERVIEW_EVENTS));
  const [bookings,setBookings]=useState<CandidateBooking[]>(()=>readStorage(CANDIDATE_BOOKINGS_STORAGE_KEY,[]));
  const [rules]=useState<BookingRuleFormValue[]>(()=>readStorage(BOOKING_RULES_STORAGE_KEY,INITIAL_BOOKING_RULES));
  const existingEvent=events.find(e=>e.meetingLink?.includes(`token=${token}`)||e.candidateBookingLink?.includes(`token=${token}`)||Object.values(e.candidateMeetingLinks||{}).some(link=>link.includes(`token=${token}`))||(params.get('eventId')&&e.id===params.get('eventId')&&(e.candidateIds||[]).includes(requestedCandidateId)));
  const existingBooking=bookings.find(b=>b.token===token);
  const invitedCandidate=candidates.find(c=>c.id===requestedCandidateId);
  const positionId=existingEvent?.positionId||existingBooking?.positionId||requestedPositionId||findPositionId(invitedCandidate||candidates[0],positions);
  const interviewType=existingEvent?.interviewStageType||requestedType||'hr';
  const position=positions.find(p=>p.id===positionId);
  const configuredFlow=getCandidateFlow(invitedCandidate||candidates[0],position);
  const canonicalTarget=interviewType==='ai'?'AI面试':interviewType==='business'?'业务部门面试':'HR面试';
  const runtimeStage=configuredFlow.find(label=>canonicalizeRecruitingStage(label)===canonicalTarget&&(!requestedRound||roundFromStageLabel(label)===requestedRound))
    || configuredFlow.find(label=>canonicalizeRecruitingStage(label)===canonicalTarget)
    || canonicalTarget;
  const stageConfig=stageConfigForRuntimeLabel(position?.recruitingStages||configuredFlow,position?.recruitingStageConfigs,runtimeStage);
  const meetingMode=existingEvent?.meetingMode||(interviewType==='ai'?'online':stageConfig?.meetingMode||'online');
  const offlineAddress=existingEvent?.offlineAddress||stageConfig?.offlineAddress||'';
  const bookingMode=stageConfig?.bookingMode||'candidate-select';
  const [candidateName,setCandidateName]=useState(invitedCandidate?.name||existingEvent?.candidateName||existingBooking?.candidateName||'候选人');
  const candidateSessionKey=`s_ai_candidate_session_${requestedCandidateId||token}`;
  const [candidatePhone,setCandidatePhone]=useState(invitedCandidate?.phone||'');
  const [candidateOtp,setCandidateOtp]=useState('');
  const [candidateOtpSent,setCandidateOtpSent]=useState(false);
  const [candidateActivated,setCandidateActivated]=useState(()=>localStorage.getItem(candidateSessionKey)==='active');
  const [selectedSlot,setSelectedSlot]=useState<{date:string;time:string}|null>(null);
  const [changeMode,setChangeMode]=useState(false);
  const [roomEvent,setRoomEvent]=useState<InterviewEvent|null>(null);
  const rule=rules.find(r=>r.positionId===positionId&&r.interviewStageType===interviewType)
    ||rules.find(r=>r.positionId===positionId&&r.interviewStageType==='hr')
    ||rules.find(r=>r.positionId===positionId)||rules[0];
  const organization=readOrganization();
  const activeEvent=events.find(e=>e.id===existingBooking?.eventId)||existingEvent;
  const isGroupInterview=Boolean(activeEvent?.interviewFormat==='group'||(activeEvent?.candidateIds?.length||0)>1);
  const isConfirmed=Boolean(activeEvent&&activeEvent.status!=='cancelled'&&!changeMode);
  const dates=weekDates();
  const times=DEFAULT_BUSINESS_SLOTS;
  const bookingOwnerAvailability=readStorage<BusinessAvailability>(BUSINESS_AVAILABILITY_STORAGE_KEY,DEFAULT_BUSINESS_AVAILABILITY);
  const eligibleInterviewerIds=()=>interviewType==='ai'?[]:(rule?.interviewerIds||[]).filter(id=>organization.members.some(member=>member.id===id&&member.employmentStatus==='active'&&member.canInterview!==false));
  const freeInterviewerIds=(date:string,time:string,end:string)=>eligibleInterviewerIds().filter(id=>!events.some(e=>e.status!=='cancelled'&&e.id!==activeEvent?.id&&e.date===date&&e.startTime<end&&e.endTime>time&&e.interviewerIds?.includes(id)));
  const slotAvailable=(date:string,time:string)=>{
    if(interviewType==='ai')return true;
    if(!rule||rule.unavailableDates.includes(date))return false;
    const override=rule.specificDateSlots[date];
    const ownerAllowed=interviewType!=='business'||(bookingOwnerAvailability[weekdayName(date)]||[]).includes(time);
    const allowed=interviewType==='business'?ownerAllowed:(override?override.includes(time):rule.weeklySlots.includes(`${weekdayName(date)}|${time}`));
    if(!allowed)return false;
    const end=addMinutes(time,rule.durationMinutes);
    return freeInterviewerIds(date,time,end).length>0;
  };
  const confirm=()=>{
    if(!selectedSlot)return;
    const duration=interviewType==='ai'?45:(rule?.durationMinutes||45);
    const end=addMinutes(selectedSlot.time,duration);
    if(changeMode&&activeEvent){
      const nextEvents=events.map(e=>e.id===activeEvent.id?{...e,status:'change-requested' as const,changeRequest:{requestedDate:selectedSlot.date,requestedStartTime:selectedSlot.time,requestedEndTime:end,requestedAt:new Date().toISOString()}}:e);
      setEvents(nextEvents);writeStorage(EVENTS_STORAGE_KEY,nextEvents);
      const storedRecords=readStorage<InterviewRecord[]>(RECORDS_STORAGE_KEY,INITIAL_INTERVIEW_RECORDS);
      const linked=storedRecords.find(record=>record.eventId===activeEvent.id)||storedRecords.find(record=>record.candidateId===activeEvent.candidateId&&record.interviewRound===activeEvent.interviewRound&&record.status!=='cancelled');
      if(linked){writeStorage(RECORDS_STORAGE_KEY,storedRecords.map(record=>record.id===linked.id?{...record,status:'change-requested' as const}:record));window.dispatchEvent(new CustomEvent('s-ai-interview:records-changed'));}
      appendInterviewProcessLog({candidateId:activeEvent.candidateId,candidateName:activeEvent.candidateName,positionTitle:activeEvent.positionTitle,source:'manual',status:'waiting',action:'候选人提交改期申请',reason:`候选人申请调整至 ${selectedSlot.date} ${selectedSlot.time}-${end}，原时间在HR/业务确认前继续保留。`,fromStage:activeEvent.interviewRound,toStage:activeEvent.interviewRound,actor:'候选人'});
      setChangeMode(false);
      alert('改期申请已提交，原面试时间在 HR / 业务部门确认前继续保留。HR/业务部门将收到提示。');return;
    }
    const candidate=invitedCandidate||candidates.find(c=>c.name===candidateName)||candidates[0];
    const eventId=`candidate-booking-${Date.now()}`;
    const interviewerIds=interviewType==='ai'?[]:freeInterviewerIds(selectedSlot.date,selectedSlot.time,end).slice(0,1);
    if(interviewType!=='ai'&&!interviewerIds.length){alert('该时间段的面试官刚刚被其他日程占用，请重新选择。');return;}
    if(meetingMode==='offline'&&!offlineAddress.trim()){alert('该岗位的线下面试尚未配置地址，请联系招聘 HR。');return;}
    const interviewer=interviewType==='ai'?'AI 面试官':organization.members.filter(m=>interviewerIds.includes(m.id)).map(m=>m.name).join('、');
    const publishedPrompt=interviewType==='ai'?readStorage<any[]>(AI_PROMPT_VERSIONS_STORAGE_KEY,[]).find(item=>item.positionId===positionId&&item.status==='published'):undefined;
    const candidateLink=`#/candidate-interview?token=${token}&candidateId=${candidate?.id||''}&positionId=${positionId}&interviewType=${interviewType}&direct=1`;
    const event:InterviewEvent={
      id:eventId,type:'candidate-interview',title:`${candidateName} · ${position?.title||rule?.positionTitle||candidate?.position}`,
      date:selectedSlot.date,startTime:selectedSlot.time,endTime:end,candidateId:candidate?.id,candidateName,positionId,
      positionTitle:position?.title||rule?.positionTitle||candidate?.position,interviewRound:(requestedRound||'一面') as InterviewRound,
      interviewStageType:interviewType,interviewer,interviewerIds,
      bookingOwnerAccountId:recommendationId?readStorage<BusinessRecommendation[]>(BUSINESS_RECOMMENDATIONS_STORAGE_KEY,[]).find(item=>item.id===recommendationId)?.businessUserId:undefined,
      assignmentMode:interviewType==='ai'?undefined:'available-pool',attendeeIds:interviewerIds,
      meetingMode,offlineAddress:meetingMode==='offline'?offlineAddress:undefined,
      location:meetingMode==='offline'?`线下 · ${offlineAddress}`:'在线视频 · 系统面试间',
      meetingLink:meetingMode==='online'?candidateLink:undefined,candidateBookingLink:candidateLink,
      interviewerMeetingLink:meetingMode==='online'&&interviewType==='business'?`#/business-interview?eventId=${eventId}&candidateId=${candidate?.id||''}`:undefined,
      aiPromptText:interviewType==='ai'?(publishedPrompt?.prompt||position?.aiInterviewPrompt||undefined):undefined,
      promptVersion:publishedPrompt?.version,
      candidateNoticeChannels:(stageConfig.candidateNoticeChannels||['sms','email','system']) as NoticeChannel[],
      interviewerNoticeChannels:interviewType==='ai'?[]:((stageConfig.interviewerNoticeChannels||['email','system']) as NoticeChannel[]),
      status:'scheduled',source:'candidate-booked',assignedBy:'candidate-auto'
    };
    const nextEvents=[...events,event];
    const booking:CandidateBooking={token,candidateId:candidate?.id,candidateName,positionId,positionTitle:event.positionTitle||'',eventId,date:event.date,startTime:event.startTime,endTime:event.endTime,status:'confirmed'};
    const nextBookings=[...bookings.filter(b=>b.token!==token),booking];
    setEvents(nextEvents);setBookings(nextBookings);writeStorage(EVENTS_STORAGE_KEY,nextEvents);writeStorage(CANDIDATE_BOOKINGS_STORAGE_KEY,nextBookings);
    const currentRecords=readStorage<InterviewRecord[]>(RECORDS_STORAGE_KEY,INITIAL_INTERVIEW_RECORDS);
    const pendingRecord=currentRecords.find(r=>r.candidateId===(candidate?.id||'')&&r.status==='candidate-confirming'&&(r.candidateInviteLink?.includes(`token=${token}`)||r.candidateInviteLink?.includes(token)));
    const record:InterviewRecord={
      id:pendingRecord?.id||`record-${eventId}`,eventId,candidateId:candidate?.id||'',candidateName,
      source:pendingRecord?.source||(recommendationId?'业务推荐后候选人预约':'候选人预约'),positionTitle:event.positionTitle||'',
      interviewRound:event.interviewRound||'一面',interviewer:interviewer||'AI 面试官',interviewerRole:interviewType==='ai'?'AI面试官':interviewType==='business'?'业务面试官':'HR',
      interviewTime:`${event.date} ${event.startTime}`,durationMinutes:duration,status:'scheduled',result:'none',aiSummaryStatus:'pending',interviewStageType:interviewType,
      meetingMode,offlineAddress:meetingMode==='offline'?offlineAddress:undefined,bookingMode,interviewerAssignment:stageConfig?.interviewerAssignment||'auto-pool',
      feedbackRequired:false,candidateInviteLink:event.candidateBookingLink,interviewerInviteLink:event.interviewerMeetingLink
    };
    writeStorage(RECORDS_STORAGE_KEY,[record,...currentRecords.filter(r=>r.id!==record.id)]);
    window.dispatchEvent(new CustomEvent('s-ai-interview:records-changed'));
    if(recommendationId){const recs=readStorage<BusinessRecommendation[]>(BUSINESS_RECOMMENDATIONS_STORAGE_KEY,[]);writeStorage(BUSINESS_RECOMMENDATIONS_STORAGE_KEY,recs.map(r=>r.id===recommendationId?{...r,status:'scheduled'}:r));}
    setSelectedSlot(null);
  };
  const requestCancellation=()=>{if(!activeEvent)return;const requestedAt=new Date().toISOString();const next=events.map(e=>e.id===activeEvent.id?{...e,status:'change-requested' as const,cancelRequest:{requestedAt,reason:'候选人申请取消面试，等待 HR 确认。'}}:e);setEvents(next);writeStorage(EVENTS_STORAGE_KEY,next);appendInterviewProcessLog({candidateId:activeEvent.candidateId,candidateName:activeEvent.candidateName,positionTitle:activeEvent.positionTitle,source:'manual',status:'waiting',action:'候选人提交取消申请',reason:'原面试时间继续保留，等待 HR 确认取消并通知相关人员。',fromStage:activeEvent.interviewRound,toStage:activeEvent.interviewRound,actor:'候选人'});alert('取消申请已提交给 HR。HR 确认前，原面试时间继续保留。');};
  if(!candidateActivated){
    const activate=()=>{if(!/^1\d{10}$/.test(candidatePhone)){alert('请输入接收面试邀请的11位手机号。');return;}if(invitedCandidate?.phone&&candidatePhone!==invitedCandidate.phone){alert('手机号与候选人档案不一致，请联系 HR 核对。');return;}if(!candidateOtpSent){setCandidateOtpSent(true);alert('演示验证码已发送，请输入任意 6 位数字完成激活。');return;}if(!/^\d{6}$/.test(candidateOtp)){alert('请输入 6 位短信验证码。');return;}localStorage.setItem(candidateSessionKey,'active');setCandidateActivated(true);};
    return <div className="min-h-screen bg-slate-950 p-4"><div className="mx-auto flex min-h-[90vh] max-w-5xl items-center justify-center"><section className="w-full max-w-md rounded-3xl bg-white p-6 text-slate-800"><span className="flex h-11 w-11 items-center justify-center rounded-2xl bg-blue-50 text-blue-600"><LockKeyhole className="h-5 w-5"/></span><h1 className="mt-4 text-lg font-black">候选人账号激活</h1><p className="mt-2 text-sm leading-6 text-slate-500">候选人账号已在简历入库时由系统创建。请使用接收邀请的手机号验证并绑定当前面试邀请。</p><div className="mt-5 space-y-3"><input value={candidatePhone} onChange={event=>setCandidatePhone(event.target.value.replace(/\D/g,'').slice(0,11))} placeholder="手机号" className="h-11 w-full rounded-xl border border-slate-200 px-3 text-sm"/>{candidateOtpSent&&<input value={candidateOtp} onChange={event=>setCandidateOtp(event.target.value.replace(/\D/g,'').slice(0,6))} placeholder="6 位验证码" className="h-11 w-full rounded-xl border border-slate-200 px-3 text-sm"/>}<button onClick={activate} className="inline-flex h-11 w-full items-center justify-center gap-2 rounded-xl bg-blue-600 text-sm font-bold text-white"><LogIn className="h-4 w-4"/>{candidateOtpSent?'验证并进入我的面试':'获取验证码'}</button><div className="rounded-xl bg-slate-50 p-3 text-xs leading-5 text-slate-500">候选人端仅展示本人的选时、确认、设备检测和面试入口，不展示内部日志、实时转写、AI 评分和报告。</div></div></section></div></div>;
  }
  if(roomEvent){
    if(roomEvent.meetingMode==='offline')return <div className="min-h-screen bg-slate-50 p-6"><div className="mx-auto mt-24 max-w-xl rounded-3xl bg-white p-8 text-center shadow-sm"><h1 className="text-xl font-black">本场为线下面试</h1><p className="mt-3 text-sm text-slate-500">请于 {roomEvent.date} {roomEvent.startTime} 前往：</p><p className="mt-4 rounded-2xl bg-amber-50 p-4 text-base font-bold text-amber-800">{roomEvent.offlineAddress||roomEvent.location}</p><button onClick={()=>setRoomEvent(null)} className="mt-5 rounded-xl border border-slate-200 px-4 py-2 text-sm font-bold">返回面试信息</button></div></div>;
    return <InterviewRoom event={roomEvent} candidate={invitedCandidate||candidates.find(c=>c.id===roomEvent.candidateId)} candidates={candidates.filter(c=>(roomEvent.candidateIds?.length?roomEvent.candidateIds:[roomEvent.candidateId]).includes(c.id))} role="candidate" compactCandidateOnly onClose={()=>setRoomEvent(null)}/>;
  }
  const typeLabel=interviewType==='ai'?'AI 面试':interviewType==='business'?'业务部门面试':'HR 面试';
  return <div className="min-h-screen bg-slate-50 p-4 text-slate-800"><div className="mx-auto max-w-6xl">
    <header className="py-3"><p className="text-sm font-black text-slate-950">世纪云猎 · 候选人面试</p><p className="mt-0.5 text-xs text-slate-400">已验证候选人账号 · {typeLabel}</p></header>
    {isConfirmed&&activeEvent?<section className="mt-10 rounded-3xl border border-slate-200 bg-white p-7 shadow-sm"><div className="mx-auto max-w-3xl text-center">
      <span className="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl bg-emerald-50 text-emerald-600"><CheckCircle2 className="h-6 w-6"/></span>
      <h1 className="mt-4 text-xl font-black">面试时间已确认</h1>
      <p className="mt-2 text-sm text-slate-500">{activeEvent.meetingMode==='offline'?'本场为线下面试，请按时到达指定地址。':'下次打开本链接即可查看安排并进入在线视频面试。'}</p>
      <div className={`mt-5 grid gap-2 rounded-2xl bg-slate-50 p-4 text-left ${activeEvent.meetingMode==='offline'?'md:grid-cols-4':'md:grid-cols-3'}`}>
        <div><p className="text-xs text-slate-400">面试岗位</p><p className="mt-1 text-sm font-bold">{activeEvent.positionTitle}</p></div>
        <div><p className="text-xs text-slate-400">面试时间</p><p className="mt-1 text-sm font-bold">{activeEvent.date}<br/>{activeEvent.startTime}-{activeEvent.endTime}</p></div>
        <div><p className="text-xs text-slate-400">面试方式</p><p className="mt-1 text-sm font-bold">{activeEvent.meetingMode==='offline'?'线下面试':'在线视频'}</p></div>
        {activeEvent.meetingMode==='offline'&&<div><p className="text-xs text-slate-400">面试地址</p><p className="mt-1 text-sm font-bold text-amber-700">{activeEvent.offlineAddress||activeEvent.location}</p></div>}
      </div>
      {isGroupInterview&&<div className="mt-4 rounded-2xl border border-blue-100 bg-blue-50/60 p-4 text-left"><div className="flex items-center justify-between"><b className="text-sm text-blue-800">多人面试安排</b><span className="rounded-full bg-white px-2 py-1 text-xs font-black text-blue-700">{activeEvent.candidateIds?.length||1} 位候选人 · {activeEvent.interviewerIds?.length||1} 位面试官</span></div><p className="mt-2 text-xs leading-5 text-blue-700">所有参会人使用各自邀请链接进入同一面试间。本场采用统一排期，如需改期请联系招聘负责人协调全部参会人。</p></div>}
      <div className="mt-5 flex flex-wrap justify-center gap-2">
        {activeEvent.meetingMode!=='offline'&&<button onClick={()=>setRoomEvent(activeEvent)} className="inline-flex h-10 items-center gap-2 rounded-xl bg-blue-600 px-5 text-sm font-bold text-white"><Video className="h-4 w-4"/>测试设备并进入面试</button>}
        {!isGroupInterview&&<button onClick={()=>{setChangeMode(true);setSelectedSlot(null);}} className="h-10 rounded-xl border border-slate-200 px-4 text-sm font-bold text-slate-600">申请改期</button>}
        <button onClick={requestCancellation} className="h-10 rounded-xl border border-rose-200 px-4 text-sm font-bold text-rose-600">联系 HR 申请取消</button>
      </div>
    </div></section>:bookingMode==='hr-schedule'&&!activeEvent?<section className="mt-10 rounded-3xl border border-slate-200 bg-white p-8 text-center shadow-sm"><Clock3 className="mx-auto h-8 w-8 text-blue-600"/><h1 className="mt-4 text-xl font-black">等待招聘负责人安排时间</h1><p className="mt-2 text-sm text-slate-500">该岗位的 {typeLabel} 采用人工排期。HR / 业务部门确认面试官和时间后，会通过已选择的通知方式发送时间{meetingMode==='offline'?'和线下面试地址':'及在线视频入口'}。</p></section>:<section className="mt-5 grid grid-cols-1 gap-4 lg:grid-cols-[290px_minmax(0,1fr)]">
      <aside className="rounded-2xl border border-slate-200 bg-white p-4"><h2 className="text-base font-black">{changeMode?'申请新的面试时间':'选择面试时间'}</h2><p className="mt-1 text-sm leading-6 text-slate-500">岗位和面试类型由邀请链接锁定，候选人只需确认自己的信息并选择可用时间。</p>
        <label className="mt-4 block text-sm font-bold text-slate-600">您的姓名<input value={candidateName} onChange={e=>setCandidateName(e.target.value)} className="mt-1 h-10 w-full rounded-xl border border-slate-200 px-3 text-sm"/></label>
        <div className="mt-3 rounded-xl border border-slate-200 bg-slate-50 p-3"><p className="text-xs text-slate-400">面试岗位</p><p className="mt-1 text-sm font-black">{position?.title||rule?.positionTitle}</p><p className="mt-2 text-xs font-bold text-blue-600">{typeLabel} · {meetingMode==='offline'?'线下面试':'在线视频'}</p>{meetingMode==='offline'&&<p className="mt-2 rounded-lg bg-amber-50 px-3 py-2 text-xs font-bold text-amber-700">面试地址：{offlineAddress||'待招聘负责人确认'}</p>}</div>
      </aside>
      <main className="rounded-2xl border border-slate-200 bg-white p-4"><div><h2 className="text-base font-black">候选人可预约时间</h2><p className="mt-0.5 text-xs text-slate-400">系统已综合预约规则和面试官日历，只有真正可用的时间可以选择。</p></div>
        <div className="mt-3 overflow-hidden rounded-xl border border-slate-200"><div className="grid grid-cols-[60px_repeat(7,1fr)] bg-slate-50"><div className="p-2 text-center text-xs text-slate-400">时间</div>{dates.map(date=><div key={date} className="p-2 text-center text-xs font-bold text-slate-600">{weekdayName(date)}<br/>{date.slice(5)}</div>)}</div>{times.map(time=><div key={time} className="grid grid-cols-[60px_repeat(7,1fr)] border-t border-slate-100"><div className="p-2 text-center text-xs text-slate-400">{time}</div>{dates.map(date=>{const available=slotAvailable(date,time);const selected=selectedSlot?.date===date&&selectedSlot.time===time;return <button key={`${date}-${time}`} disabled={!available} onClick={()=>setSelectedSlot({date,time})} className={`h-10 border-l border-slate-100 text-xs font-bold ${selected?'bg-blue-600 text-white':available?'bg-emerald-50 text-emerald-700':'bg-slate-50 text-slate-300'}`}>{selected?'已选择':available?'可预约':'不可约'}</button>})}</div>)}</div>
        <div className="mt-4 flex items-center justify-between"><p className="text-sm text-slate-500">{selectedSlot?`已选择：${selectedSlot.date} ${selectedSlot.time}`:'请选择一个绿色时间段'}</p><button disabled={!selectedSlot||!candidateName.trim()} onClick={confirm} className="h-10 rounded-xl bg-blue-600 px-5 text-sm font-bold text-white disabled:bg-slate-300">{changeMode?'提交改期申请':'确认面试时间'}</button></div>
      </main>
    </section>}
  </div></div>;
}

function statusLabel(status:Candidate['status']){
  const map:Record<Candidate['status'],{text:string;color:string}>={resume_review:{text:'待初筛',color:'bg-amber-50 text-amber-700 border-amber-100'},interview:{text:'面试中',color:'bg-blue-50 text-blue-700 border-blue-100'},offer:{text:'Offer发放',color:'bg-purple-50 text-purple-700 border-purple-100'},onboarded:{text:'已入职',color:'bg-emerald-50 text-emerald-700 border-emerald-100'},rejected:{text:'已淘汰',color:'bg-rose-50 text-rose-700 border-rose-100'},pending_review:{text:'待审核',color:'bg-orange-50 text-orange-700 border-orange-100'},archived:{text:'人才库',color:'bg-slate-50 text-slate-600 border-slate-200'}};
  return map[status];
}

function BusinessPortal({candidates,positions,onExit}:Omit<ExternalInterviewEntryProps,'mode'>){
  const savedSession=readStorage<{memberId?:string;name:string;phone:string;departmentId?:string}|null>(BUSINESS_SESSION_STORAGE_KEY,null);
  const [auth,setAuth]=useState(()=>{if(!savedSession)return false;const org=readOrganization();const member=org.members.find(item=>(savedSession.memberId?item.id===savedSession.memberId:item.name===savedSession.name&&item.phone===savedSession.phone)&&item.employmentStatus==='active');return Boolean(member&&member.name===savedSession.name&&member.phone===savedSession.phone&&(member.permissions?.businessReview||member.permissions?.manageInterview));});
  const [name,setName]=useState(savedSession?.name||'演示成员02');
  const [phone,setPhone]=useState(savedSession?.phone||'10000000008');
  const [businessAuthMethod,setBusinessAuthMethod]=useState<'otp'|'password'>('otp');
  const [businessOtp,setBusinessOtp]=useState('');
  const [businessOtpSent,setBusinessOtpSent]=useState(false);
  const [businessPassword,setBusinessPassword]=useState('');
  const [businessPasswordConfirm,setBusinessPasswordConfirm]=useState('');
  const [businessNeedsPassword,setBusinessNeedsPassword]=useState(false);
  const params=parseHashParams();
  const requestedId=params.get('candidateId')||'';
  const requestedEventId=params.get('eventId')||'';
  const [grants,setGrants]=useState<BusinessCandidateGrant[]>(()=>readStorage(BUSINESS_CANDIDATE_GRANTS_STORAGE_KEY,INITIAL_BUSINESS_CANDIDATE_GRANTS));
  const [organization,setOrganization]=useState(()=>readOrganization());
  const [events,setEvents]=useState<InterviewEvent[]>(()=>readStorage(EVENTS_STORAGE_KEY,INITIAL_INTERVIEW_EVENTS));
  const [recommendations,setRecommendations]=useState<BusinessRecommendation[]>(()=>readStorage(BUSINESS_RECOMMENDATIONS_STORAGE_KEY,[]));
  const [evaluations,setEvaluations]=useState<InterviewEvaluation[]>(()=>readStorage(INTERVIEW_EVALUATIONS_STORAGE_KEY,[]));
  const [records,setRecords]=useState<InterviewRecord[]>(()=>readStorage(RECORDS_STORAGE_KEY,INITIAL_INTERVIEW_RECORDS));
  const [query,setQuery]=useState('');
  const [flowFilter,setFlowFilter]=useState<string>('all');
  const [pipeline,setPipeline]=useState<Record<string,{stage?:string;stageLabel?:string;updatedAt?:string;note?:string;authority?:string}>>(()=>readStorage('s_ai_candidate_pipeline_v1',{}));
  const [businessPage,setBusinessPage]=useState<'candidates'|'calendar'>('candidates');
  const [selectedId,setSelectedId]=useState(requestedId);
  const [detailTab,setDetailTab]=useState<'resume'|'interview-evaluation'>('resume');
  const [room,setRoom]=useState(false);
  const [showRecommend,setShowRecommend]=useState(false);
  const [round,setRound]=useState<InterviewRound>('一面');
  const [resumeEvaluation,setResumeEvaluation]=useState('');
  const [recommendNote,setRecommendNote]=useState('候选人简历与岗位要求匹配，建议进入业务面试进一步验证核心项目、结果证据和业务判断。');
  const [humanScore,setHumanScore]=useState(86);
  const [humanText,setHumanText]=useState('');
  const [humanResult,setHumanResult]=useState<'passed'|'rejected'|''>('');
  const [combinedText,setCombinedText]=useState('');

  useEffect(()=>{
    const sync=()=>{setGrants(readStorage(BUSINESS_CANDIDATE_GRANTS_STORAGE_KEY,INITIAL_BUSINESS_CANDIDATE_GRANTS));setOrganization(readOrganization());setEvents(readStorage(EVENTS_STORAGE_KEY,INITIAL_INTERVIEW_EVENTS));setRecommendations(readStorage(BUSINESS_RECOMMENDATIONS_STORAGE_KEY,[]));setEvaluations(readStorage(INTERVIEW_EVALUATIONS_STORAGE_KEY,[]));setRecords(readStorage(RECORDS_STORAGE_KEY,INITIAL_INTERVIEW_RECORDS));setPipeline(readStorage('s_ai_candidate_pipeline_v1',{}));};
    window.addEventListener('storage',sync);window.addEventListener('focus',sync);window.addEventListener('s-ai-interview:records-changed',sync);window.addEventListener('s-ai-interview:pipeline-changed',sync);window.addEventListener('s-ai-interview:business-shares-changed',sync);
    return()=>{window.removeEventListener('storage',sync);window.removeEventListener('focus',sync);window.removeEventListener('s-ai-interview:records-changed',sync);window.removeEventListener('s-ai-interview:pipeline-changed',sync);window.removeEventListener('s-ai-interview:business-shares-changed',sync);};
  },[]);
  const businessMember=organization.members.find(member=>(savedSession?.memberId?member.id===savedSession.memberId:member.name===name.trim()&&member.phone===phone.trim())&&member.employmentStatus==='active');
  const memberGrants=businessMember?grants.filter(grant=>grant.reviewerId===businessMember.id&&grant.departmentId===businessMember.departmentId):[];
  const visibleGrantIds=new Set(memberGrants.map(grant=>grant.candidateId));
  const visible=candidates.filter(candidate=>visibleGrantIds.has(candidate.id));
  const visiblePositionIds=Array.from(new Set(visible.map(candidate=>findCandidatePosition(candidate,positions)?.id).filter(Boolean) as string[]));
  const visiblePositions=positions.filter(position=>visiblePositionIds.includes(position.id));
  const candidateStageLabel=(candidate:Candidate)=>{const position=findCandidatePosition(candidate,positions);const stored=pipeline[candidate.id] as any;const configured=getCandidateFlow(candidate,position);if(stored?.stageLabel){if(configured.includes(stored.stageLabel))return stored.stageLabel;const canonical=canonicalizeRecruitingStage(stored.stageLabel);const storedRound=/面/.test(stored.stageLabel)?roundFromStageLabel(stored.stageLabel):'';const exactRound=configured.find(label=>canonicalizeRecruitingStage(label)===canonical&&(!storedRound||roundFromStageLabel(label)===storedRound));if(exactRound)return exactRound;const mapped=configured.find(label=>canonicalizeRecruitingStage(label)===canonical);if(mapped)return mapped;}const byBroad=stored?.stage?configured.find(label=>broadStageFromLabel(label)===stored.stage):undefined;return byBroad||initialStageLabel(candidate,position,records,stored);};
  const businessStageOptions=Array.from(new Set(visible.flatMap(candidate=>{const position=findCandidatePosition(candidate,positions);const current=candidateStageLabel(candidate);return [...getCandidateFlow(candidate,position).filter(label=>['business_review','business_round2','offer','completed'].includes(broadStageFromLabel(label))),current];}))).filter(Boolean);
  const stageCounts=visible.reduce((acc,candidate)=>{const label=candidateStageLabel(candidate);acc[label]=(acc[label]||0)+1;return acc;},{} as Record<string,number>);
  const filtered=visible.filter(candidate=>(flowFilter==='all'||candidateStageLabel(candidate)===flowFilter)&&(!query.trim()||`${candidate.name} ${candidate.position} ${candidate.lastCompany||''} ${candidate.currentPosition||''}`.toLowerCase().includes(query.trim().toLowerCase())));
  const selected=visible.find(candidate=>candidate.id===selectedId);
  const candidateEvents=selected?events.filter(item=>item.candidateId===selected.id&&item.interviewStageType==='business').sort((a,b)=>`${b.date}${b.startTime}`.localeCompare(`${a.date}${a.startTime}`)):[];
  const event=candidateEvents.find(item=>item.id===requestedEventId)||candidateEvents.find(item=>['scheduled','rescheduled'].includes(item.status))||candidateEvents[0];
  const existingEvaluation=event?evaluations.find(item=>item.eventId===event.id):undefined;
  const selectedInterviewRecords=selected?records.filter(record=>record.candidateId===selected.id&&record.status!=='cancelled'):[];
  const activeInterviewRecord=selectedInterviewRecords.find(record=>['candidate-confirming','scheduled','rescheduled','change-requested','feedback-pending'].includes(record.status));
  const currentBusinessRecord=event?selectedInterviewRecords.find(record=>record.eventId===event.id):selectedInterviewRecords.find(record=>record.interviewStageType==='business'&&['scheduled','rescheduled','feedback-pending'].includes(record.status));
  const canEnterBusinessInterview=Boolean(event&&event.meetingMode!=='offline'&&['scheduled','rescheduled'].includes(event.status)&&!existingEvaluation);
  const businessResultLabel=existingEvaluation?.humanConfirmed ? (existingEvaluation.humanResult==='passed'?'面试通过':existingEvaluation.humanResult==='rejected'?'面试不通过':'待反馈') : existingEvaluation ? '待评价' : '';
  const latestRecommendation=selected?recommendations.find(item=>item.candidateId===selected.id):undefined;
  const recommendationLabel=latestRecommendation?.status==='candidate-booking'||latestRecommendation?.status==='pending-hr'?'已推荐 · 等待候选人选时':latestRecommendation?.status==='scheduled'?'已排期':latestRecommendation?.status==='approved'?'已推荐':latestRecommendation?.status==='rejected'?'已取消':'';
  const selectedStageLabel=selected?candidateStageLabel(selected):'';
  const selectedBroadStage=selected?broadStageFromLabel(selectedStageLabel):null;
  const selectedPosition=selected?findCandidatePosition(selected,visiblePositions):undefined;
  const selectedFlow=selected&&selectedPosition?getCandidateFlow(selected,selectedPosition):[];

  useEffect(()=>{
    if(!selected)return;
    setResumeEvaluation(localStorage.getItem(`s_ai_business_resume_eval_${selected.id}`)||'');
    const selectedEval=event?readStorage<InterviewEvaluation[]>(INTERVIEW_EVALUATIONS_STORAGE_KEY,[]).find(item=>item.eventId===event.id):undefined;
    setHumanScore(selectedEval?.humanScore??86);setHumanText(selectedEval?.humanEvaluation||'');setHumanResult(selectedEval?.humanResult==='passed'||selectedEval?.humanResult==='rejected'?selectedEval.humanResult:'');setCombinedText(selectedEval?.combinedEvaluation||'');
  },[selected?.id,event?.id]);

  if(room&&event&&selected)return <InterviewRoom event={event} candidate={selected} candidates={visible.filter(c=>(event.candidateIds?.length?event.candidateIds:[event.candidateId]).includes(c.id))} role="business" onClose={()=>setRoom(false)}/>;
  if(!auth){
    const submitBusinessLogin=()=>{
      const normalizedPhone=phone.trim();
      if(!/^1\d{10}$/.test(normalizedPhone)){alert('请输入正确的11位手机号。');return;}
      const org=readOrganization();
      const member=org.members.find(item=>item.phone===normalizedPhone&&item.employmentStatus==='active');
      if(!member){alert('该手机号未由 HR 创建业务账号，请联系 HR 在“设置 → 组织架构”添加。');return;}
      if(!(member.permissions?.businessReview||member.permissions?.manageInterview)){alert('该账号尚未获得业务简历筛选/面试权限，请联系招聘 HR 授权。');return;}
      const passwords=readStorage<Record<string,string>>('s_ai_business_passwords_v1',{});
      if(businessAuthMethod==='password'){
        if(!passwords[normalizedPhone]){alert('该账号尚未设置密码，请切换“手机号验证码”完成首次登录。');return;}
        if(passwords[normalizedPhone]!==businessPassword){alert('密码错误，请重试或使用手机号验证码登录。');return;}
      }else{
        if(!businessOtpSent){setBusinessOtpSent(true);alert('演示验证码已发送，请输入任意 6 位数字。');return;}
        if(!/^\d{6}$/.test(businessOtp)){alert('请输入 6 位短信验证码。');return;}
        if(!passwords[normalizedPhone]){setName(member.name);setBusinessNeedsPassword(true);return;}
      }
      setName(member.name);setOrganization(org);writeStorage(BUSINESS_SESSION_STORAGE_KEY,{memberId:member.id,name:member.name,phone:normalizedPhone,departmentId:member.departmentId});setAuth(true);
    };
    const finishPasswordSetup=()=>{const normalizedPhone=phone.trim();if(businessPassword.length<6){alert('密码至少 6 位。');return;}if(businessPassword!==businessPasswordConfirm){alert('两次输入的密码不一致。');return;}const org=readOrganization();const member=org.members.find(item=>item.phone===normalizedPhone&&item.employmentStatus==='active');if(!member)return;const passwords=readStorage<Record<string,string>>('s_ai_business_passwords_v1',{});writeStorage('s_ai_business_passwords_v1',{...passwords,[normalizedPhone]:businessPassword});writeStorage(BUSINESS_SESSION_STORAGE_KEY,{memberId:member.id,name:member.name,phone:normalizedPhone,departmentId:member.departmentId});setName(member.name);setOrganization(org);setAuth(true);};
    return <div className="business-portal min-h-screen bg-slate-950 p-4 text-white"><div className="mx-auto flex min-h-[90vh] max-w-5xl items-center justify-center"><section className="w-full max-w-md rounded-3xl bg-white p-6 text-slate-800"><span className="flex h-11 w-11 items-center justify-center rounded-2xl bg-blue-50 text-blue-600"><LockKeyhole className="h-5 w-5"/></span><h1 className="mt-4 text-lg font-black">{businessNeedsPassword?'仅设演示密码，勿用真实密码':'业务招聘工作台'}</h1><p className="mt-2 text-sm leading-6 text-slate-500">{businessNeedsPassword?'手机号验证已通过。设置密码后，以后可使用密码或验证码登录。':'账号由 HR 录入姓名、手机号和部门后创建，业务端不提供注册入口。'}</p>{businessNeedsPassword?<div className="mt-5 space-y-3"><input type="password" value={businessPassword} onChange={event=>setBusinessPassword(event.target.value)} placeholder="设置密码（至少 6 位）" className="h-11 w-full rounded-xl border border-slate-200 px-3 text-sm"/><input type="password" value={businessPasswordConfirm} onChange={event=>setBusinessPasswordConfirm(event.target.value)} placeholder="再次输入密码" className="h-11 w-full rounded-xl border border-slate-200 px-3 text-sm"/><button onClick={finishPasswordSetup} className="inline-flex h-11 w-full items-center justify-center gap-2 rounded-xl bg-blue-600 text-sm font-bold text-white"><LogIn className="h-4 w-4"/>保存密码并进入业务端</button></div>:<div className="mt-5 space-y-3"><div className="grid grid-cols-2 rounded-xl bg-slate-100 p-1"><button onClick={()=>setBusinessAuthMethod('otp')} className={`h-9 rounded-lg text-xs font-black ${businessAuthMethod==='otp'?'bg-white text-blue-700 shadow-sm':'text-slate-500'}`}>手机号验证码</button><button onClick={()=>setBusinessAuthMethod('password')} className={`h-9 rounded-lg text-xs font-black ${businessAuthMethod==='password'?'bg-white text-blue-700 shadow-sm':'text-slate-500'}`}>密码登录</button></div><input value={phone} onChange={e=>{setPhone(e.target.value.replace(/\D/g,'').slice(0,11));setBusinessOtpSent(false);}} placeholder="HR 录入的手机号" className="h-11 w-full rounded-xl border border-slate-200 px-3 text-sm"/>{businessAuthMethod==='otp'&&businessOtpSent&&<input value={businessOtp} onChange={event=>setBusinessOtp(event.target.value.replace(/\D/g,'').slice(0,6))} placeholder="6 位验证码" className="h-11 w-full rounded-xl border border-slate-200 px-3 text-sm"/>}{businessAuthMethod==='password'&&<input type="password" value={businessPassword} onChange={event=>setBusinessPassword(event.target.value)} placeholder="密码" className="h-11 w-full rounded-xl border border-slate-200 px-3 text-sm"/>}<button onClick={submitBusinessLogin} className="inline-flex h-11 w-full items-center justify-center gap-2 rounded-xl bg-blue-600 text-sm font-bold text-white"><LogIn className="h-4 w-4"/>{businessAuthMethod==='otp'&&!businessOtpSent?'获取验证码':businessAuthMethod==='otp'?'验证并登录':'使用密码登录'}</button><div className="rounded-xl bg-slate-50 p-3 text-xs leading-5 text-slate-500">登录后仅能查看 HR 精确授权给本人的简历；同部门未授权人员和其他部门账号均不可见。</div></div>}</section></div></div>;
  }

  if(businessPage==='calendar'&&businessMember)return <BusinessCalendarPanel events={events} setEvents={setEvents} candidates={visible} positions={visiblePositions} businessUserName={name} businessMemberId={businessMember.id} onBack={()=>setBusinessPage('candidates')} onEnter={(event)=>{setSelectedId(event.candidateId||'');setRoom(true);}}/>;

  const saveResumeEval=()=>{if(!selected)return;localStorage.setItem(`s_ai_business_resume_eval_${selected.id}`,resumeEvaluation);window.dispatchEvent(new CustomEvent('s-ai-interview:business-resume-evaluation',{detail:{candidateId:selected.id}}));alert('简历评价已保存并同步给 HR。');};
  const rejectResume=()=>{if(!selected)return;const now=new Date().toISOString();const reason=resumeEvaluation.trim()||'业务部门确认该候选人简历不通过。';const list=readStorage<any[]>('s_ai_business_resume_decisions_v1',[]);const item={id:`resume-reject-${selected.id}-${Date.now()}`,candidateId:selected.id,candidateName:selected.name,positionTitle:selected.position,result:'rejected',businessUserName:name,note:reason,createdAt:now};writeStorage('s_ai_business_resume_decisions_v1',[item,...list]);const signals=inferResumeRejectionSignals(selected,reason);collectInterviewBadCase({id:`resume-bad-business-${selected.id}-${Date.now()}`,eventId:`resume-business-${selected.id}-${Date.now()}`,candidateId:selected.id,candidateName:selected.name,positionTitle:selected.position,interviewRound:'业务部门简历筛选',interviewerRole:'业务部门',interviewerName:name,humanEvaluation:reason,aiEvaluation:selected.aiSummary||'AI简历评价作为辅助证据',createdAt:now,promptTarget:'resume-screening',sourceKind:'business-resume-reject',...signals});const nextPipeline={...pipeline,[selected.id]:{...(pipeline[selected.id]||{}),stage:'rejected',stageLabel:'已淘汰',updatedAt:now,note:'业务部门确认简历不通过',authority:'manual'}};setPipeline(nextPipeline);writeStorage('s_ai_candidate_pipeline_v1',nextPipeline);window.dispatchEvent(new CustomEvent('s-ai-interview:business-resume-decision',{detail:item}));window.dispatchEvent(new CustomEvent('s-ai-interview:pipeline-changed'));alert('已确认简历不通过，流程已停止并同步给 HR。');};
  const recommend=()=>{
    if(!selected)return;
    const position=findCandidatePosition(selected,positions);
    const flow=getPositionFlow(position);
    const currentLabel=candidateStageLabel(selected);
    let currentIndex=flow.indexOf(currentLabel);
    if(currentIndex<0)currentIndex=flow.findIndex(label=>broadStageFromLabel(label)===broadStageFromLabel(currentLabel));
    const nextStage=currentIndex>=0&&currentIndex<flow.length-1?flow[currentIndex+1]:currentLabel;
    const nextBroad=broadStageFromLabel(nextStage);
    const now=new Date().toISOString();
    const decisions=readStorage<any[]>('s_ai_business_resume_decisions_v1',[]);
    writeStorage('s_ai_business_resume_decisions_v1',[{id:`resume-pass-${selected.id}-${Date.now()}`,candidateId:selected.id,candidateName:selected.name,positionTitle:selected.position,result:'passed',businessUserName:name,note:recommendNote.trim()||'业务部门简历筛选通过。',createdAt:now},...decisions]);

    if(nextBroad!=='business_round2'){
      const nextPipeline={...pipeline,[selected.id]:{...(pipeline[selected.id]||{}),stage:nextBroad,stageLabel:nextStage,updatedAt:now,note:`业务部门简历筛选通过，按岗位流程进入「${nextStage}」`,authority:'manual'}};
      setPipeline(nextPipeline);writeStorage('s_ai_candidate_pipeline_v1',nextPipeline);
      window.dispatchEvent(new CustomEvent('s-ai-interview:business-resume-decision'));
      window.dispatchEvent(new CustomEvent('s-ai-interview:pipeline-changed'));
      setShowRecommend(false);
      alert(`已确认简历通过，候选人已按岗位设置进入「${nextStage}」。`);
      return;
    }

    const active=records.find(record=>record.candidateId===selected.id&&['candidate-confirming','scheduled','rescheduled','change-requested','feedback-pending'].includes(record.status));
    if(active){alert(`当前已有${active.interviewRound}正在推进，不能重复创建面试。`);return;}
    const expectedRound=roundFromStageLabel(nextStage) as InterviewRound;
    const positionId=position?.id||findPositionId(selected,positions);
    const config=stageConfigForRuntimeLabel(position?.recruitingStages||flow,position?.recruitingStageConfigs,nextStage);
    const meetingMode=config.meetingMode||'online';
    const offlineAddress=(config.offlineAddress||'').trim();
    const bookingMode=config.bookingMode||'candidate-select';
    const assignment=config.interviewerAssignment||'auto-pool';
    setRound(expectedRound);
    const nextPipeline={...pipeline,[selected.id]:{...(pipeline[selected.id]||{}),stage:nextBroad,stageLabel:nextStage,updatedAt:now,note:`业务部门简历筛选通过，进入「${nextStage}」`,authority:'manual'}};
    setPipeline(nextPipeline);writeStorage('s_ai_candidate_pipeline_v1',nextPipeline);
    window.dispatchEvent(new CustomEvent('s-ai-interview:business-resume-decision'));
    window.dispatchEvent(new CustomEvent('s-ai-interview:pipeline-changed'));
    if(meetingMode==='offline'&&!offlineAddress){setShowRecommend(false);alert(`已确认简历通过并进入「${nextStage}」，但该节点设置为线下面试且尚未填写地址。请联系 HR 在岗位流程中补充地址后再排期。`);return;}
    if(bookingMode==='hr-schedule'||assignment==='manual'){
      const alerts=readStorage<any[]>('s_ai_business_hr_alerts_v1',[]);
      writeStorage('s_ai_business_hr_alerts_v1',[{id:`biz-schedule-${Date.now()}`,candidateId:selected.id,candidateName:selected.name,positionTitle:selected.position,type:'hr-schedule-required',message:`${name}已确认简历通过，请 HR 安排「${nextStage}」时间${assignment==='manual'?' 并指定面试官':''}。`,createdAt:now,read:false},...alerts]);
      setShowRecommend(false);
      alert(`已确认简历通过并通知 HR 安排「${nextStage}」${assignment==='manual'?' 及指定面试官':''}。业务端不直接修改候选人面试时间。`);return;
    }
    const id=`biz-rec-${Date.now()}`;const token=`business-rec-${id}`;
    const link=`#/candidate-interview?token=${token}&candidateId=${encodeURIComponent(selected.id)}&positionId=${encodeURIComponent(positionId)}&interviewType=business&round=${encodeURIComponent(expectedRound)}&recommendationId=${encodeURIComponent(id)}`;
    const item:BusinessRecommendation={id,candidateId:selected.id,candidateName:selected.name,positionId,positionTitle:selected.position,businessUserName:name,businessUserId:businessMember?.id,round:expectedRound,resumeEvaluation,recommendationNote:recommendNote,status:'candidate-booking',createdAt:now,candidateInviteLink:link};
    const next=[item,...recommendations];setRecommendations(next);writeStorage(BUSINESS_RECOMMENDATIONS_STORAGE_KEY,next);
    const pending:InterviewRecord={id:`record-recommend-${id}`,candidateId:selected.id,candidateName:selected.name,source:'业务部门简历筛选通过',positionTitle:selected.position,interviewRound:expectedRound,interviewer:'待候选人选时后按空闲自动分配',interviewerRole:'业务面试官',interviewTime:'待候选人选择',durationMinutes:60,status:'candidate-confirming',result:'none',aiSummaryStatus:'pending',interviewStageType:'business',meetingMode,offlineAddress:meetingMode==='offline'?offlineAddress:undefined,bookingMode,interviewerAssignment:assignment,feedbackRequired:false,candidateInviteLink:link,interviewerInviteLink:meetingMode==='online'?`#/business-interview?candidateId=${encodeURIComponent(selected.id)}`:undefined};
    const nextRecords=[pending,...records.filter(r=>r.id!==pending.id)];setRecords(nextRecords);writeStorage(RECORDS_STORAGE_KEY,nextRecords);
    window.dispatchEvent(new CustomEvent('s-ai-interview:records-changed'));
    setShowRecommend(false);void copyText(fullLink(link));
    alert(`已确认简历通过。候选人选时链接已生成；确认时间后系统将通知${meetingMode==='offline'?`线下面试地址：${offlineAddress}`:'在线视频入口'}。`);
  };
  const regenerate=()=>{
    if(!selected||!event)return;
    if(!existingEvaluation){alert('本轮面试尚未结束。AI 面试总结会在结束面试后生成，生成后由业务面试官确认本轮结果。');return;}
    if(!humanResult){alert('请选择通过或不通过。');return;}
    const aiScore=existingEvaluation.aiScore||selected.aiInterviewScore||84;
    const now=new Date().toISOString();
    const hasHumanText=Boolean(humanText.trim());
    const combined=hasHumanText
      ? `业务面试官已确认本轮结果：${humanResult==='passed'?'通过':'不通过'}。人工评价：${humanText.trim()} AI 面试总结作为辅助证据。`
      : `业务面试官已确认本轮结果：${humanResult==='passed'?'通过':'不通过'}。未填写人工评价文字，采用 AI 面试总结作为本轮评价内容。`;
    const entry:InterviewEvaluation={
      ...existingEvaluation,eventId:event.id,candidateId:selected.id,aiScore,
      humanScore,humanResult,humanEvaluation:humanText.trim()||undefined,humanConfirmed:true,humanConfirmedAt:now,
      combinedScore:Math.round(humanScore*0.7+aiScore*0.3),combinedEvaluation:combined,updatedAt:now
    };
    const current=readStorage<InterviewEvaluation[]>(INTERVIEW_EVALUATIONS_STORAGE_KEY,[]);
    const next=[entry,...current.filter(item=>item.eventId!==event.id)];
    writeStorage(INTERVIEW_EVALUATIONS_STORAGE_KEY,next);setEvaluations(next);setCombinedText(combined);
    const records=readStorage<InterviewRecord[]>(RECORDS_STORAGE_KEY,INITIAL_INTERVIEW_RECORDS);
    const existingRecord=records.find(record=>record.eventId===event.id)||records.find(record=>record.id===`record-${event.id}`)||records.find(record=>record.candidateId===selected.id&&record.interviewTime.startsWith(event.date));
    if(existingRecord){
      const updated:InterviewRecord={...existingRecord,interviewStageType:'business',status:'completed',result:humanResult,feedbackRequired:false,feedbackDueAt:undefined,feedbackConfirmedAt:now,candidateNotificationStatus:'pending',aiSummaryStatus:'generated',aiScore,combinedScore:entry.combinedScore,combinedEvaluation:combined};
      writeStorage(RECORDS_STORAGE_KEY,[updated,...records.filter(record=>record.id!==updated.id)]);
      window.dispatchEvent(new CustomEvent('s-ai-interview:records-changed'));
    }
    alert('本轮业务面试结果已确认并同步给 HR。');
  };

  const businessEvaluationSlot = existingEvaluation ? (
    <section className="rounded-2xl border border-orange-100 bg-orange-50/40 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h4 className="text-xs font-black text-slate-900">业务面试反馈</h4>
          <p className="mt-1 text-xs text-slate-500">面试结束后由本轮业务面试官确认结果；评价文字可选，未填写时采用 AI 面试总结。</p>
        </div>
        <span className={`rounded-full px-2.5 py-1 text-xs font-black ${existingEvaluation.humanConfirmed?(existingEvaluation.humanResult==='passed'?'bg-emerald-100 text-emerald-700':existingEvaluation.humanResult==='rejected'?'bg-rose-100 text-rose-700':'bg-slate-100 text-slate-600'):'bg-orange-100 text-orange-700'}`}>{existingEvaluation.humanConfirmed?businessResultLabel:'待业务面试官评价'}</span>
      </div>
      {!existingEvaluation.humanConfirmed ? <>
        <div className="mt-3 grid grid-cols-2 gap-2">{([['passed','通过'],['rejected','不通过']] as const).map(([value,label])=><button key={value} onClick={()=>setHumanResult(value)} className={`rounded-xl border py-2 text-xs font-bold ${humanResult===value?'border-orange-300 bg-white text-orange-700':'border-slate-200 bg-white text-slate-600'}`}>{label}</button>)}</div>
        <div className="mt-3 flex flex-wrap items-center gap-3 rounded-xl bg-white p-3">
          <span className="text-xs font-bold text-slate-600">人工评分</span>
          <input type="number" min={0} max={100} value={humanScore} onChange={e=>setHumanScore(Math.max(0,Math.min(100,Number(e.target.value)||0)))} className="h-9 w-24 rounded-xl border border-slate-200 px-3 text-center text-sm font-black"/>
          <span className="text-xs text-slate-400">0–100</span>
        </div>
        <textarea value={humanText} onChange={e=>setHumanText(e.target.value)} rows={5} placeholder="可选：填写面试过程评价；留空则采用 AI 面试总结作为评价正文。" className="mt-3 w-full resize-none rounded-xl border border-slate-200 bg-white p-3 text-xs leading-5 outline-none focus:border-orange-300"/>
        <button disabled={!event||!humanResult} onClick={regenerate} className="mt-3 inline-flex items-center justify-center gap-2 rounded-xl bg-orange-500 px-5 py-2.5 text-xs font-black text-white disabled:bg-slate-300"><Sparkles className="h-3.5 w-3.5"/>确认本轮结果</button>
      </> : <div className="mt-3 rounded-xl border border-slate-200 bg-white p-3 text-xs leading-5 text-slate-600"><b>面试官反馈：</b>{existingEvaluation.humanEvaluation||'未填写人工评价，已采用 AI 面试总结。'}</div>}
      <div className="mt-3 rounded-xl border border-violet-100 bg-violet-50 p-3">
        <div className="flex items-center justify-between gap-2"><span className="text-xs font-black text-violet-800">AI 评价参考</span><span className="text-sm font-black text-violet-700">{existingEvaluation.aiScore||selected?.aiInterviewScore||'—'}{existingEvaluation.aiScore||selected?.aiInterviewScore?'分':''}</span></div>
        <p className="mt-2 text-xs leading-5 text-violet-800/80">{existingEvaluation.aiEvaluation||'AI 面试总结生成后将在这里作为业务面试官的辅助参考。'}</p>
      </div>
    </section>
  ) : null;

  if(selected)return <div className="business-portal min-h-screen bg-[#f8fafc] p-5 text-slate-800">
    <div className="mx-auto max-w-[1680px]">
      <header className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <button onClick={()=>setSelectedId('')} className="rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-700">← 返回候选人</button>
          <div><h1 className="text-lg font-black text-slate-950">{selected.name} · 业务评审</h1><p className="mt-1 text-xs text-slate-500">{selected.position}</p></div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <span className={`rounded-full border px-3 py-1.5 text-xs font-black ${stageColorClass(selectedStageLabel)}`}>{selectedBroadStage==='business_review'?'业务部门简历筛选':selectedStageLabel}</span>
          {canEnterBusinessInterview&&<button onClick={()=>setRoom(true)} className="inline-flex h-10 items-center gap-2 rounded-xl bg-blue-600 px-4 text-xs font-bold text-white"><Video className="h-4 w-4"/>进入面试</button>}
          {existingEvaluation&&!existingEvaluation.humanConfirmed&&<button onClick={()=>setTimeout(()=>document.getElementById('business-interview-feedback')?.scrollIntoView({behavior:'smooth',block:'center'}),0)} className="inline-flex h-10 items-center gap-2 rounded-xl bg-orange-500 px-4 text-xs font-bold text-white"><Sparkles className="h-4 w-4"/>提交评价</button>}
          <button onClick={()=>{localStorage.removeItem(BUSINESS_SESSION_STORAGE_KEY);setAuth(false);}} className="rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold">退出账号</button>

        </div>
      </header>

      <section className="mb-4 rounded-2xl border border-slate-200 bg-white p-4 shadow-sm">
        <div className="flex flex-wrap items-center gap-2">
          {selectedFlow.map((label,index)=>{const active=label===selectedStageLabel;const selectedIndex=selectedFlow.indexOf(selectedStageLabel)>=0?selectedFlow.indexOf(selectedStageLabel):selectedFlow.findIndex(item=>broadStageFromLabel(item)===broadStageFromLabel(selectedStageLabel));const passed=selectedIndex>index;return <React.Fragment key={label}><span className={`rounded-lg border px-3 py-2 text-xs font-bold ${active?stageColorClass(label):passed?'border-emerald-100 bg-emerald-50 text-emerald-700':'border-slate-200 bg-slate-50 text-slate-500'}`}>{broadStageFromLabel(label)==='business_review'?'业务部门简历筛选':label}</span>{index<selectedFlow.length-1&&<span className="text-slate-300">→</span>}</React.Fragment>})}
        </div>
      </section>

      {selectedBroadStage==='business_review'&&<section className="mb-4 grid gap-4 xl:grid-cols-2">
        <div className="rounded-2xl border border-violet-100 bg-violet-50/50 p-5 shadow-sm">
          <div className="flex items-center justify-between"><div className="flex items-center gap-2"><Sparkles className="h-5 w-5 text-violet-600"/><h2 className="text-base font-black text-violet-950">AI 简历评价</h2></div><span className="text-3xl font-black text-violet-700">{selected.aiResumeScore||selected.matchScore}</span></div>
          <p className="mt-4 text-sm leading-7 text-violet-900/80">{selected.aiSummary||selected.experience||'AI 已根据岗位要求、工作经历与项目证据形成简历匹配判断。'}</p>
          <div className="mt-3 flex flex-wrap gap-2">{(selected.aiHighlights||selected.skills).slice(0,5).map((item,index)=><span key={index} className="rounded-lg bg-white/80 px-2.5 py-1.5 text-xs font-bold text-emerald-700">{item}</span>)}</div>
          {selected.aiRisks?.length?<p className="mt-3 rounded-xl bg-amber-50 p-3 text-xs leading-5 text-amber-800">风险：{selected.aiRisks.slice(0,4).join('；')}</p>:null}
        </div>
        <div className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm">
          <h2 className="text-base font-black text-slate-950">业务部门确认简历是否通过</h2>
          <textarea value={resumeEvaluation} onChange={e=>setResumeEvaluation(e.target.value)} rows={6} placeholder="填写岗位匹配、项目真实性、业务能力亮点或风险点（可选）" className="mt-4 w-full resize-none rounded-2xl border border-slate-200 p-4 text-sm leading-6 outline-none focus:border-blue-400"/>
          <div className="mt-4 flex flex-wrap justify-end gap-2"><button onClick={saveResumeEval} className="rounded-xl border border-slate-200 bg-white px-4 py-2.5 text-xs font-bold text-slate-700">仅保存评价</button><button onClick={rejectResume} className="rounded-xl border border-rose-200 bg-rose-50 px-4 py-2.5 text-xs font-bold text-rose-700">简历不通过</button><button onClick={()=>setShowRecommend(true)} className="rounded-xl bg-emerald-600 px-4 py-2.5 text-xs font-bold text-white">简历通过</button></div>
        </div>
      </section>}

      {selectedBroadStage!=='business_review'&&<section className="mb-4 rounded-2xl border border-blue-100 bg-blue-50/40 p-4"><div className="flex flex-wrap items-center justify-between gap-3"><div><p className="text-xs font-bold text-blue-600">当前业务待办</p><p className="mt-1 text-base font-black text-slate-950">{canEnterBusinessInterview?'参加业务面试':existingEvaluation&&!existingEvaluation.humanConfirmed?'提交本轮面试评价':recommendationLabel||'查看候选人档案与当前流程'}</p></div>{recommendationLabel&&<span className="rounded-full bg-white px-3 py-1.5 text-xs font-bold text-amber-700">{recommendationLabel}</span>}</div></section>}

      <ResumeDetailView candidate={selected} allCandidates={visible} onSelectCandidate={candidate=>setSelectedId(candidate.id)} onClose={()=>setSelectedId('')} onUpdateCandidate={()=>{}} currentRole="hiring_manager" allPositions={visiblePositions} recruitingStages={selectedPosition?.recruitingStages} resumeTemplateId={selectedPosition?.resumeTemplateId} businessEvaluationSlot={businessEvaluationSlot}/>

      {showRecommend&&<div className="fixed inset-0 z-[230] flex items-center justify-center bg-slate-950/40 p-4"><button className="absolute inset-0" onClick={()=>setShowRecommend(false)}/><section className="relative w-full max-w-lg rounded-3xl bg-white p-6 shadow-2xl"><h2 className="text-lg font-black">确认候选人简历通过</h2><p className="mt-2 text-sm text-slate-500">确认后按该岗位设置的下一流程推进；若下一节点为业务面试，将生成候选人选时链接。</p><div className="mt-4 rounded-xl bg-slate-50 p-3"><p className="text-sm font-black">{selected.name}</p><p className="mt-1 text-xs text-slate-500">{selected.position}</p></div><label className="mt-4 block text-xs font-bold text-slate-600">确认说明<textarea value={recommendNote} onChange={e=>setRecommendNote(e.target.value)} rows={5} className="mt-2 w-full resize-none rounded-xl border border-slate-200 p-3 text-sm"/></label><div className="mt-4 flex justify-end gap-2"><button onClick={()=>setShowRecommend(false)} className="rounded-xl border border-slate-200 px-4 py-2.5 text-xs font-bold">取消</button><button onClick={recommend} className="rounded-xl bg-emerald-600 px-4 py-2.5 text-xs font-bold text-white">确认通过并继续</button></div></section></div>}
    </div>
  </div>;

  const remindHr=(candidate:Candidate)=>{
    const stageLabel=candidateStageLabel(candidate);
    const list=readStorage<any[]>('s_ai_business_hr_reminders_v1',[]);
    const item={id:`biz-hr-remind-${candidate.id}-${Date.now()}`,candidateId:candidate.id,candidateName:candidate.name,positionTitle:candidate.position,stageLabel,businessUserName:name,createdAt:new Date().toISOString()};
    writeStorage('s_ai_business_hr_reminders_v1',[item,...list].slice(0,50));
    window.dispatchEvent(new CustomEvent('s-ai-interview:business-hr-reminder',{detail:item}));
    alert(`已提醒 HR 推进【${candidate.name}】当前流程：${stageLabel}`);
  };
  const sendBusinessTip=(candidate:Candidate,record?:InterviewRecord)=>{
    const notices=readStorage<any[]>('s_ai_business_hr_alerts_v1',[]);
    const message=record?.status==='change-requested'?'候选人已提交改期申请，请HR/业务负责人确认新的时间安排。':'请关注该候选人的当前面试安排与后续推进。';
    writeStorage('s_ai_business_hr_alerts_v1',[{id:`biz-tip-${Date.now()}`,candidateId:candidate.id,candidateName:candidate.name,positionTitle:candidate.position,type:'business-tip',message,createdAt:new Date().toISOString(),read:false},...notices]);
    appendInterviewProcessLog({candidateId:candidate.id,candidateName:candidate.name,positionTitle:candidate.position,source:'manual',action:'业务部门发送提示',reason:message,status:'success'});
    window.dispatchEvent(new CustomEvent('s-ai-interview:business-alert'));
    alert(`已向HR发送提示：${message}`);
  };
  const quickRejectResume=(candidate:Candidate)=>{
    const now=new Date().toISOString();
    const list=readStorage<any[]>('s_ai_business_resume_decisions_v1',[]);
    const item={id:`resume-reject-${candidate.id}-${Date.now()}`,candidateId:candidate.id,candidateName:candidate.name,positionTitle:candidate.position,result:'rejected',businessUserName:name,note:'业务部门确认该候选人简历不通过。',createdAt:now};
    writeStorage('s_ai_business_resume_decisions_v1',[item,...list]);
    const signals=inferResumeRejectionSignals(candidate,item.note);collectInterviewBadCase({id:`resume-bad-business-${candidate.id}-${Date.now()}`,eventId:`resume-business-${candidate.id}-${Date.now()}`,candidateId:candidate.id,candidateName:candidate.name,positionTitle:candidate.position,interviewRound:'业务部门简历筛选',interviewerRole:'业务部门',interviewerName:name,humanEvaluation:item.note,aiEvaluation:candidate.aiSummary||'AI简历评价作为辅助证据',createdAt:now,promptTarget:'resume-screening',sourceKind:'business-resume-reject',...signals});
    const nextPipeline={...pipeline,[candidate.id]:{...(pipeline[candidate.id]||{}),stage:'rejected',stageLabel:'已淘汰',updatedAt:now,note:'业务部门确认简历不通过',authority:'manual'}};
    setPipeline(nextPipeline);writeStorage('s_ai_candidate_pipeline_v1',nextPipeline);
    window.dispatchEvent(new CustomEvent('s-ai-interview:business-resume-decision',{detail:item}));
    window.dispatchEvent(new CustomEvent('s-ai-interview:pipeline-changed'));
    alert(`已确认【${candidate.name}】简历不通过，流程已停止并同步给 HR。`);
  };

  return (
    <div className="business-portal min-h-screen bg-[#f8fafc] p-5 text-slate-800">
      <div className="mx-auto max-w-[1680px]">
        <header className="flex flex-wrap items-center justify-between gap-3 py-3">
          <div>
            <h1 className="text-lg font-black text-slate-950">业务部门 · 招聘工作台</h1>
            <p className="mt-1 text-xs text-slate-500">{businessMember?`${organization.departments.find(department=>department.id===businessMember.departmentId)?.name||'未设置部门'} · ${businessMember.name}`:'当前账号'} · 仅展示 HR 指定给本人的候选人</p>
          </div>
          <div className="flex gap-2">
            <div className="inline-flex rounded-xl bg-slate-100 p-1"><button className="rounded-lg bg-white px-3 py-2 text-xs font-black text-blue-600 shadow-sm">候选人流程</button><button onClick={()=>setBusinessPage('calendar')} className="inline-flex items-center gap-1.5 rounded-lg px-3 py-2 text-xs font-bold text-slate-500"><CalendarDays className="h-3.5 w-3.5"/>面试日历</button></div>
            <button onClick={()=>{localStorage.removeItem(BUSINESS_SESSION_STORAGE_KEY);setAuth(false);}} className="rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold">退出账号</button>

          </div>
        </header>

        <section className="mb-3 rounded-2xl border border-gray-100 bg-white p-4 shadow-sm">
          <div className="flex flex-col justify-between gap-3 md:flex-row md:items-center">
            <div>
              <h2 className="text-lg font-bold text-gray-950">我的候选人</h2>
              <p className="mt-1 text-xs text-gray-500">共 {visible.length} 位候选人由 HR 指定给你查阅；未指定给你的简历及其他部门数据不会显示。</p>
            </div>
            <label className="relative"><Search className="absolute left-3 top-2.5 h-4 w-4 text-gray-400"/><input value={query} onChange={e=>setQuery(e.target.value)} placeholder="搜索姓名、前司、岗位..." className="w-64 rounded-xl border border-gray-200 bg-gray-50 py-2 pl-9 pr-3 text-xs outline-none focus:border-black"/></label>
          </div>
          <div className="mt-4 flex flex-wrap gap-2">
            <button onClick={()=>setFlowFilter('all')} className={`rounded-xl border px-4 py-2.5 text-xs font-black transition ${flowFilter==='all'?'border-slate-900 bg-slate-900 text-white':'border-slate-200 bg-white text-slate-600 hover:bg-slate-50'}`}>全部候选人 <span className="ml-1.5 opacity-70">{visible.length}</span></button>
            {businessStageOptions.map(label=><button key={label} onClick={()=>setFlowFilter(label)} className={`rounded-xl border px-4 py-2.5 text-xs font-black transition ${flowFilter===label?`${stageColorClass(label)} ring-1 ring-current/10`:'border-slate-200 bg-white text-slate-600 hover:bg-slate-50'}`}>{broadStageFromLabel(label)==='business_review'?'业务部门简历筛选':label}<span className="ml-1.5 rounded-full bg-white/80 px-1.5 py-0.5 text-xs">{stageCounts[label]||0}</span></button>)}
          </div>
        </section>

        <div className="overflow-hidden rounded-2xl border border-gray-100 bg-white shadow-sm">
          <div className="overflow-x-auto">
            <table className="w-full min-w-[1120px] border-collapse text-left text-sm">
              <thead><tr className="border-b border-gray-100 bg-gray-50 text-xs font-bold text-gray-500"><th className="p-4 pl-5">候选人</th><th className="p-4">申请岗位</th><th className="p-4">岗位流程</th><th className="p-4">当前业务待办</th><th className="p-4">评价参考</th><th className="p-4 text-right pr-5">操作</th></tr></thead>
              <tbody className="divide-y divide-gray-100 font-medium text-gray-700">
                {filtered.map(candidate=>{
                  const stageLabel=candidateStageLabel(candidate);
                  const broad=broadStageFromLabel(stageLabel);
                  const candidateRecords=records.filter(record=>record.candidateId===candidate.id&&record.status!=='cancelled').sort((a,b)=>(b.interviewTime||'').localeCompare(a.interviewTime||''));
                  const businessRecord=candidateRecords.find(record=>record.interviewStageType==='business'||record.interviewerRole==='业务面试官');
                  const businessEvent=businessRecord?.eventId?events.find(item=>item.id===businessRecord.eventId):events.find(item=>item.candidateId===candidate.id&&item.interviewStageType==='business'&&['scheduled','rescheduled'].includes(item.status));
                  const businessEval=businessEvent?evaluations.find(item=>item.eventId===businessEvent.id):undefined;
                  const businessReady=Boolean(businessEvent&&['scheduled','rescheduled'].includes(businessEvent.status)&&!businessEval);
                  const businessWaiting=businessRecord?.status==='candidate-confirming';
                  const businessFeedback=localStorage.getItem(`s_ai_business_resume_eval_${candidate.id}`)||'';
                  const todoText=broad==='business_review'?'确认候选人简历是否通过':businessWaiting?'等待候选人选择面试时间':businessReady?`${businessEvent?.date} ${businessEvent?.startTime} · 参加业务面试`:businessEval&&!businessEval.humanConfirmed?'提交本轮面试评价':broad==='offer'?'等待 HR / Offer 流程推进':broad==='completed'?'招聘流程已完成':broad==='rejected'?'候选人已淘汰':'查看当前岗位流程';
                  const reference=businessFeedback||businessEval?.humanEvaluation||candidate.aiSummary||'暂无业务评价';
                  return <tr key={candidate.id} className="hover:bg-blue-50/20">
                    <td className="p-4 pl-5"><button onClick={()=>{setSelectedId(candidate.id);setDetailTab('resume');}} className="group flex items-center gap-3 text-left"><span className="flex h-10 w-10 items-center justify-center rounded-full bg-blue-600 text-sm font-bold text-white">{candidate.avatar||candidate.name.slice(0,1)}</span><div><span className="flex items-center gap-1 text-sm font-bold text-gray-950 group-hover:text-blue-600">{candidate.name}<ArrowUpRight className="h-3.5 w-3.5 opacity-0 group-hover:opacity-100"/></span><span className="mt-1 block text-xs text-gray-400">{candidate.education.split(' • ')[0]}</span></div></button></td>
                    <td className="max-w-[220px] p-4 text-sm font-bold text-gray-800">{candidate.position.split(' (')[0]}</td>
                    <td className="p-4"><span className={`inline-flex rounded-full border px-3 py-1.5 text-xs font-black ${stageColorClass(stageLabel)}`}>{broad==='business_review'?'业务部门简历筛选':stageLabel}</span></td>
                    <td className="max-w-[280px] p-4"><p className="text-sm font-bold text-gray-900">{todoText}</p>{businessRecord&&<p className="mt-1 text-xs text-gray-500">{businessRecord.interviewRound} · {businessRecord.interviewer}</p>}</td>
                    <td className="max-w-[300px] p-4"><div className="flex items-center gap-2"><span className="rounded-lg border border-violet-100 bg-violet-50 px-2 py-1 text-xs font-black text-violet-700">AI简历 {candidate.aiResumeScore||candidate.matchScore}</span></div><p className="mt-2 line-clamp-2 text-xs leading-5 text-gray-500">{reference}</p></td>
                    <td className="p-4 text-right pr-5"><div className="flex flex-wrap justify-end gap-2"><button onClick={()=>{setSelectedId(candidate.id);setDetailTab('resume');}} className="rounded-lg border border-gray-200 bg-white px-3 py-2 text-xs font-bold text-gray-700">查看档案</button>{broad==='business_review'&&!businessRecord&&<><button onClick={()=>quickRejectResume(candidate)} className="rounded-lg border border-rose-200 bg-rose-50 px-3 py-2 text-xs font-bold text-rose-700">简历不通过</button><button onClick={()=>{setSelectedId(candidate.id);setShowRecommend(true);}} className="rounded-lg bg-emerald-600 px-3 py-2 text-xs font-bold text-white">简历通过</button></>}{businessWaiting&&<span className="rounded-lg bg-amber-50 px-3 py-2 text-xs font-bold text-amber-700">待候选人选时</span>}{businessReady&&<button onClick={()=>{setSelectedId(candidate.id);setDetailTab('resume');setRoom(true);}} className="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 px-3 py-2 text-xs font-bold text-white"><Video className="h-3.5 w-3.5"/>进入面试</button>}{businessEval&&!businessEval.humanConfirmed&&<button onClick={()=>{setSelectedId(candidate.id);setDetailTab('resume');setTimeout(()=>document.getElementById('business-interview-feedback')?.scrollIntoView({behavior:'smooth',block:'center'}),80);}} className="rounded-lg bg-orange-500 px-3 py-2 text-xs font-bold text-white">提交评价</button>}{businessRecord?.status==='change-requested'&&<button onClick={()=>sendBusinessTip(candidate,businessRecord)} className="rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs font-bold text-amber-700">提示</button>}{!['completed','rejected'].includes(broad)&&broad!=='business_review'&&!businessReady&&!(businessEval&&!businessEval.humanConfirmed)&&<button onClick={()=>remindHr(candidate)} className="rounded-lg border border-cyan-200 bg-cyan-50 px-3 py-2 text-xs font-bold text-cyan-700">提醒 HR</button>}</div></td>
                  </tr>;
                })}
              </tbody>
            </table>
            {filtered.length===0&&<div className="p-12 text-center text-sm text-slate-400">当前筛选条件下暂无候选人</div>}
          </div>
        </div>
      </div>
    </div>
  );
}

export default function ExternalInterviewEntry({mode,candidates,positions,onExit}:ExternalInterviewEntryProps){return mode==='candidate'?<CandidatePortal candidates={candidates} positions={positions} onExit={onExit}/>:<BusinessPortal candidates={candidates} positions={positions} onExit={onExit}/>;}
