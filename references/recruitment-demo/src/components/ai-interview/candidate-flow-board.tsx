/* 招聘演示副本，已适配虚构数据与本地运行。 */
import React, { useMemo, useState } from 'react';
import { CheckCircle2, Circle, Clock3, FileText, MapPin, UserRound, Video, X, XCircle } from 'lucide-react';
import { Candidate } from '../../types';
import { InterviewRecord } from './interview-types';
import { broadStageFromLabel, cleanStageLabel, stageColorClass, stageLabelForRecord } from './interview-flow-utils';
import { describeStageResponsibility } from './interview-reminder-engine';

interface FlowHistoryLike {
  from?: { stageLabel?: string; updatedAt?: string };
  to?: { stageLabel?: string; updatedAt?: string };
  createdAt?: string;
  undoneAt?: string;
  action?: string;
}
interface PipelineLike { stageLabel?: string; updatedAt?: string; note?: string; }
export interface CandidateFlowBoardRow { candidate: Candidate; stageLabel: string; flow: string[]; records: InterviewRecord[]; history: FlowHistoryLike[]; pipeline?: PipelineLike; }
interface CandidateFlowBoardProps { rows: CandidateFlowBoardRow[]; selected: Set<string>; onToggleSelected: (candidateId: string) => void; onOpenCandidate: (candidateId: string) => void; }

const STATUS_LABEL:Record<string,string>={scheduled:'待面试','candidate-confirming':'待候选人选时','feedback-pending':'待反馈',completed:'已完成',cancelled:'已取消',rescheduled:'已改期','change-requested':'申请改期'};
const RESULT_LABEL:Record<string,string>={passed:'通过',pending:'待反馈',rejected:'不通过',none:'未确认'};
function displayStageLabel(value:string){ const broad=broadStageFromLabel(value); if(broad==='screening') return 'HR简历筛选'; if(broad==='business_review') return '业务部门简历筛选'; return value; }
function getStageRecord(row: CandidateFlowBoardRow, stage: string) {
  const normalized = cleanStageLabel(stage);
  return [...row.records]
    .filter(item => stageLabelForRecord(item, row.flow) === stage || (!/[（(].*面[）)]/.test(stage) && cleanStageLabel(stageLabelForRecord(item, row.flow)) === normalized))
    .sort((a,b)=>(b.interviewTime||'').localeCompare(a.interviewTime||''))[0];
}
function formatTime(value?:string){ if(!value)return '—'; const d=new Date(value.includes('T')?value:value.replace(' ','T')); return Number.isNaN(d.getTime())?value:d.toLocaleString('zh-CN',{hour12:false}); }
function stageEnteredAt(row:CandidateFlowBoardRow,stage:string){
  const norm=cleanStageLabel(stage);
  const matches=row.history.filter(item=>cleanStageLabel(item.to?.stageLabel||'')===norm).sort((a,b)=>(b.createdAt||b.to?.updatedAt||'').localeCompare(a.createdAt||a.to?.updatedAt||''));
  if(matches[0])return matches[0].createdAt||matches[0].to?.updatedAt;
  if(cleanStageLabel(row.stageLabel)===norm&&row.pipeline?.updatedAt)return row.pipeline.updatedAt;
  if(row.flow.findIndex(item=>cleanStageLabel(item)===norm)===0)return row.candidate.updateTime;
  return undefined;
}

export default function CandidateFlowBoard({ rows, selected, onToggleSelected, onOpenCandidate }: CandidateFlowBoardProps) {
  const [stageDetail,setStageDetail]=useState<{row:CandidateFlowBoardRow;stage:string;index:number}|null>(null);
  const detailRecord=useMemo(()=>stageDetail?getStageRecord(stageDetail.row,stageDetail.stage):undefined,[stageDetail]);
  const detailBroad=stageDetail?broadStageFromLabel(stageDetail.stage):'screening';
  const detailHistory=stageDetail?.row.history.filter(item=>cleanStageLabel(item.to?.stageLabel||'')===cleanStageLabel(stageDetail.stage)).sort((a,b)=>(b.createdAt||'').localeCompare(a.createdAt||''))[0];
  return <section className="space-y-3">
    {rows.map(row => {
      const isRejected = cleanStageLabel(row.stageLabel) === '已淘汰';
      const isCompleted = cleanStageLabel(row.stageLabel) === '已完成';
      const baseFlow = row.flow.slice();
      const stages = isRejected ? [...baseFlow, '已淘汰'] : isCompleted ? [...baseFlow, '已完成'] : baseFlow;
      let currentIndex = stages.findIndex(item => item === row.stageLabel);
      if (currentIndex < 0) currentIndex = stages.findIndex(item => cleanStageLabel(item) === cleanStageLabel(row.stageLabel));
      if (currentIndex < 0) currentIndex = Math.max(0, stages.length - 1);
      const latestRecord = [...row.records].filter(r=>r.status!=='cancelled').sort((a,b)=>(b.interviewTime||'').localeCompare(a.interviewTime||''))[0];
      const currentRecord = getStageRecord(row, row.stageLabel) || latestRecord;
      const currentResponsibility = describeStageResponsibility(row.stageLabel, currentRecord);

      return <article key={row.candidate.id} className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm">
        <div className="flex flex-col gap-3 xl:flex-row xl:items-center xl:justify-between">
          <div className="flex min-w-0 items-center gap-3">
            <input type="checkbox" checked={selected.has(row.candidate.id)} onChange={()=>onToggleSelected(row.candidate.id)} className="h-4 w-4 rounded border-slate-300"/>
            <button onClick={()=>onOpenCandidate(row.candidate.id)} className="flex min-w-0 items-center gap-3 text-left">
              <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-blue-600 text-sm font-black text-white">{row.candidate.avatar||row.candidate.name.slice(0,1)}</span>
              <span className="min-w-0"><b className="block truncate text-[15px] text-slate-950">{row.candidate.name}</b><small className="mt-0.5 block truncate text-xs text-slate-500">{row.candidate.position}</small></span>
            </button>
          </div>
          <div className="flex flex-wrap items-center justify-end gap-2">
            <span className={`rounded-full border px-3 py-1.5 text-xs font-black ${stageColorClass(row.stageLabel)}`}>{displayStageLabel(row.stageLabel)}</span>
            <span className="inline-flex items-center gap-1 rounded-full bg-indigo-50 px-3 py-1.5 text-xs font-bold text-indigo-700"><UserRound className="h-3.5 w-3.5"/>{currentResponsibility.ownerName}</span>
            <span className="max-w-[480px] rounded-xl bg-amber-50 px-3 py-1.5 text-xs font-bold leading-5 text-amber-800">{currentResponsibility.todo}</span>
          </div>
        </div>

        <div className="mt-5 overflow-x-auto pb-2">
          <div className="flex min-w-max items-start px-2">
            {stages.map((stage,index) => {
              const isCurrent = index === currentIndex;
              const isDone = index < currentIndex || isCompleted;
              const isRejectedNode = cleanStageLabel(stage) === '已淘汰';
              const stageRecord = getStageRecord(row, stage);
              const responsibility = describeStageResponsibility(stage, stageRecord);
              return <React.Fragment key={`${row.candidate.id}-${stage}-${index}`}>
                <button onClick={()=>setStageDetail({row,stage,index})} className="w-[150px] shrink-0 rounded-xl px-2 py-1 text-center transition hover:bg-slate-50" title="点击查看该节点详情">
                  <div className="relative mx-auto flex h-10 w-10 items-center justify-center">
                    <span className={`flex h-9 w-9 items-center justify-center rounded-full border-2 ${isRejectedNode?'border-rose-300 bg-rose-50 text-rose-600':isCurrent?'border-blue-500 bg-blue-600 text-white shadow-md shadow-blue-100':isDone?'border-emerald-300 bg-emerald-50 text-emerald-600':'border-slate-200 bg-white text-slate-300'}`}>
                      {isRejectedNode?<XCircle className="h-4 w-4"/>:isDone?<CheckCircle2 className="h-4 w-4"/>:isCurrent?<Clock3 className="h-4 w-4"/>:<Circle className="h-3.5 w-3.5"/>}
                    </span>
                  </div>
                  <p className={`mt-1 text-xs font-black ${isRejectedNode?'text-rose-700':isCurrent?'text-blue-700':isDone?'text-slate-800':'text-slate-400'}`}>{displayStageLabel(stage)}</p>
                  <p className={`mt-1 text-xs font-bold ${isCurrent?'text-blue-600':'text-slate-400'}`}>{responsibility.ownerName}</p>
                  <p className="mt-1 text-xs font-bold text-blue-500/80">详情</p>
                </button>
                {index<stages.length-1&&<div className={`mt-[19px] h-0.5 w-10 shrink-0 ${index<currentIndex?'bg-emerald-300':'bg-slate-200'}`}/>}
              </React.Fragment>;
            })}
          </div>
        </div>
        <div className="mt-3 flex justify-end border-t border-slate-100 pt-3">
          <button onClick={()=>onOpenCandidate(row.candidate.id)} className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-bold text-slate-700 hover:border-blue-200 hover:text-blue-700"><FileText className="h-3.5 w-3.5"/>完整档案</button>
        </div>
      </article>;
    })}
    {rows.length===0&&<div className="rounded-2xl border border-dashed border-slate-200 bg-white p-12 text-center text-sm text-slate-400">当前筛选条件下暂无候选人</div>}

    {stageDetail&&<div className="fixed inset-0 z-[360] flex items-center justify-center bg-slate-950/45 p-4"><button className="absolute inset-0" onClick={()=>setStageDetail(null)}/><section className="relative w-full max-w-2xl overflow-hidden rounded-3xl bg-white shadow-2xl ring-1 ring-slate-200"><header className="flex items-start justify-between border-b border-slate-100 px-5 py-4"><div><p className="text-xs font-bold text-blue-600">{stageDetail.row.candidate.name} · {stageDetail.row.candidate.position}</p><h3 className="mt-1 text-lg font-black text-slate-950">{displayStageLabel(stageDetail.stage)} · 节点详情</h3></div><button onClick={()=>setStageDetail(null)} className="rounded-xl p-2 text-slate-400 hover:bg-slate-100"><X className="h-4 w-4"/></button></header><div className="space-y-4 p-5">
      <div className="grid gap-3 sm:grid-cols-3"><div className="rounded-2xl bg-slate-50 p-3"><p className="text-xs font-bold text-slate-400">进入时间</p><p className="mt-1.5 text-sm font-black text-slate-900">{formatTime(stageEnteredAt(stageDetail.row,stageDetail.stage))}</p></div><div className="rounded-2xl bg-slate-50 p-3"><p className="text-xs font-bold text-slate-400">节点状态</p><p className="mt-1.5 text-sm font-black text-slate-900">{cleanStageLabel(stageDetail.row.stageLabel)===cleanStageLabel(stageDetail.stage)?'当前进行中':stageDetail.index<stageDetail.row.flow.findIndex(x=>cleanStageLabel(x)===cleanStageLabel(stageDetail.row.stageLabel))?'已完成':'未开始'}</p></div><div className="rounded-2xl bg-slate-50 p-3"><p className="text-xs font-bold text-slate-400">负责人</p><p className="mt-1.5 text-sm font-black text-slate-900">{describeStageResponsibility(stageDetail.stage,detailRecord).ownerName}</p></div></div>
      {detailRecord?<div className="rounded-2xl border border-blue-100 bg-blue-50/40 p-4"><div className="flex items-center gap-2"><Video className="h-4 w-4 text-blue-600"/><b className="text-sm text-slate-950">本轮面试</b></div><div className="mt-3 grid gap-3 sm:grid-cols-2"><p className="text-sm text-slate-600">面试时间：<b className="text-slate-900">{detailRecord.interviewTime||'—'}</b></p><p className="text-sm text-slate-600">面试官：<b className="text-slate-900">{detailRecord.interviewer||'—'}</b></p><p className="text-sm text-slate-600">状态：<b className="text-slate-900">{STATUS_LABEL[detailRecord.status]||detailRecord.status}</b></p><p className="text-sm text-slate-600">结果：<b className="text-slate-900">{RESULT_LABEL[detailRecord.result]||detailRecord.result}</b></p><p className="text-sm text-slate-600">面试方式：<b className="text-slate-900">{detailRecord.meetingMode==='offline'?'线下面试':'在线视频'}</b></p>{detailRecord.meetingMode==='offline'&&<p className="flex items-start gap-1 text-sm text-slate-600"><MapPin className="mt-0.5 h-4 w-4 text-amber-500"/><span>地点：<b className="text-slate-900">{detailRecord.offlineAddress||'—'}</b></span></p>}{detailRecord.aiScore!=null&&<p className="text-sm text-slate-600">AI面评：<b className="text-violet-700">{detailRecord.aiScore}</b></p>}{detailRecord.combinedScore!=null&&<p className="text-sm text-slate-600">综合评分：<b className="text-blue-700">{detailRecord.combinedScore}</b></p>}</div>{detailRecord.combinedEvaluation&&<div className="mt-3 rounded-xl bg-white p-3 text-sm leading-6 text-slate-600">{detailRecord.combinedEvaluation}</div>}</div>:<div className="rounded-2xl border border-slate-200 p-4"><b className="text-sm text-slate-950">流程记录</b><p className="mt-2 text-sm leading-6 text-slate-600">{detailBroad==='screening'?'候选人进入HR简历筛选后，由HR确认是否进入岗位下一流程。':detailBroad==='business_review'?'候选人由HR推送至业务部门，业务负责人确认简历是否通过。':detailBroad==='offer'?'候选人满足前置流程后进入Offer处理。':/待入职/.test(stageDetail.stage)?'Offer确认后进入待入职跟进。':'该节点暂无面试记录。'}</p>{detailHistory?.action&&<p className="mt-2 rounded-xl bg-slate-50 p-3 text-xs leading-5 text-slate-500">最近流程动作：{detailHistory.action}<br/>记录时间：{formatTime(detailHistory.createdAt)}</p>}</div>}
      <div className="flex justify-end"><button onClick={()=>onOpenCandidate(stageDetail.row.candidate.id)} className="rounded-xl bg-slate-950 px-4 py-2.5 text-sm font-black text-white">完整档案</button></div>
    </div></section></div>}
  </section>;
}
