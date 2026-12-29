import {
  INTERVIEW_BAD_CASES_STORAGE_KEY, INTERVIEW_FEEDBACK_CONFIG_STORAGE_KEY,
  RESUME_SCREENING_BAD_CASE_PROMPT_STORAGE_KEY
} from './interview-data';
import { InterviewBadCase, InterviewFeedbackConfig } from './interview-types';
import type { Candidate } from '../../types';

function readStorage<T>(key:string,fallback:T):T{try{const raw=localStorage.getItem(key);return raw?JSON.parse(raw) as T:fallback;}catch{return fallback;}}
function writeStorage<T>(key:string,value:T){localStorage.setItem(key,JSON.stringify(value));}

export function inferResumeRejectionSignals(candidate:Candidate, reason:string){
  const text=`${reason} ${(candidate.aiRisks||[]).join(' ')} ${(candidate.aiEvaluation?.riskWarnings||[]).join(' ')}`;
  const attention:string[]=[];
  const add=(value:string)=>{if(!attention.includes(value))attention.push(value);};
  if(/项目|成果|案例|落地|数据/.test(text))add('项目成果与量化证据');
  if(/经验|年限|经历|行业/.test(text))add('相关工作与行业经验');
  if(/技术|能力|技能|专业/.test(text))add('岗位核心能力');
  if(/稳定|跳槽|离职/.test(text))add('履历稳定性');
  if(/学历|学校|专业/.test(text))add('教育背景');
  if(/匹配|岗位|方向/.test(text))add('岗位匹配度');
  (candidate.aiRisks||[]).slice(0,2).forEach(item=>add(item.length>18?item.slice(0,18):item));
  if(!attention.length)add('岗位核心要求');
  const missing:string[]=[];
  if(!(candidate.projectHistory?.length||candidate.projectExperience?.length))missing.push('关键项目与成果证据');
  if(!(candidate.aiHighlights?.length||candidate.aiEvaluation?.evidenceSources?.length))missing.push('能力证明与可核验依据');
  if(!candidate.workHistory?.length)missing.push('完整工作经历');
  if((candidate.completeness??100)<80)missing.push('简历信息完整度');
  if(!missing.length&&/不足|缺少|欠缺|不够|不匹配/.test(text))missing.push('与岗位要求对应的明确证据');
  return {attentionPoints:attention.slice(0,4),missingSignals:missing.slice(0,4)};
}

export function collectInterviewBadCase(item:InterviewBadCase){
  const accountId=localStorage.getItem('s_ai_current_account_id')||'default-enterprise';
  const accountName=localStorage.getItem('s_ai_current_account_name')||'当前企业账户';
  const enriched:InterviewBadCase={...item,accountId:item.accountId||accountId,accountName:item.accountName||accountName,promptTarget:item.promptTarget||'resume-screening'};
  const current=readStorage<InterviewBadCase[]>(INTERVIEW_BAD_CASES_STORAGE_KEY,[]);
  const next=current.some(row=>row.eventId===enriched.eventId&&((row.accountId||'default-enterprise')===accountId))?current:[enriched,...current];
  writeStorage(INTERVIEW_BAD_CASES_STORAGE_KEY,next);
  const config=readStorage<InterviewFeedbackConfig>(INTERVIEW_FEEDBACK_CONFIG_STORAGE_KEY,{badCaseBatchSize:10});
  const unsynced=next.filter(row=>!row.syncedToResumePromptAt&&((row.accountId||'default-enterprise')===accountId)&&(row.promptTarget||'resume-screening')==='resume-screening');
  if(config.badCaseBatchSize>0&&unsynced.length>=config.badCaseBatchSize){
    const batch=unsynced.slice(0,config.badCaseBatchSize);
    const now=new Date().toISOString();
    const prompt=`以下为当前企业近期 HR / 业务部门简历筛选“不通过”样本。请提炼招聘人员稳定关注的能力、经历与风险，并识别简历中反复缺失的证据，用于优化简历筛选 Prompt。\n${batch.map((row,index)=>`${index+1}. ${row.positionTitle}｜${row.interviewerRole}｜不通过原因：${row.humanEvaluation}｜关注点：${(row.attentionPoints||[]).join('、')||'待提炼'}｜缺失项：${(row.missingSignals||[]).join('、')||'待提炼'}`).join('\n')}`;
    writeStorage(`${RESUME_SCREENING_BAD_CASE_PROMPT_STORAGE_KEY}:${accountId}`,{accountId,accountName,prompt,generatedAt:now,sourceEventIds:batch.map(row=>row.eventId)});
    writeStorage(RESUME_SCREENING_BAD_CASE_PROMPT_STORAGE_KEY,{accountId,accountName,prompt,generatedAt:now,sourceEventIds:batch.map(row=>row.eventId)});
    const ids=new Set(batch.map(row=>row.id));
    writeStorage(INTERVIEW_BAD_CASES_STORAGE_KEY,next.map(row=>ids.has(row.id)?{...row,syncedToResumePromptAt:now}:row));
    window.dispatchEvent(new CustomEvent('s-ai-interview:badcase-prompt-updated'));
  }
  window.dispatchEvent(new CustomEvent('s-ai-interview:records-changed'));
}
