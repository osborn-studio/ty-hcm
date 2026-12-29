import React from 'react';
import { AlertTriangle, BellRing, BriefcaseBusiness, CalendarClock, UserRound, X } from 'lucide-react';
import { InterviewReminderItem } from './interview-reminder-engine';

export type ReminderQuickAction = 'locate' | 'open-candidate' | 'resume-pass' | 'resume-reject' | 'remind-candidate' | 'remind-evaluator' | 'open-business' | 'offer';

interface Props { reminder: InterviewReminderItem; queueCount: number; onClose: () => void; onHandle: (reminder: InterviewReminderItem) => void; onSnooze: (reminder: InterviewReminderItem, minutes: number) => void; onQuickAction?: (reminder: InterviewReminderItem, action: ReminderQuickAction) => void; }
function actionSet(reminder: InterviewReminderItem): Array<{label:string;action:ReminderQuickAction;primary?:boolean;danger?:boolean}> {
  if (/HR简历筛选/.test(reminder.stageLabel)) return [{label:'简历通过',action:'resume-pass',primary:true},{label:'简历不通过',action:'resume-reject',danger:true},{label:'查看候选人',action:'open-candidate'}];
  if (/业务部门简历筛选/.test(reminder.stageLabel)) return [{label:'打开业务确认',action:'open-business',primary:true},{label:'查看候选人',action:'open-candidate'}];
  // 先识别“未确认时间”，避免被 interview 大类提前截获；用户可以在提醒弹窗中直接催候选人。
  if (/未选择面试时间|未确认面试时间|待候选人选时/.test(`${reminder.title} ${reminder.todo}`)) return [{label:'提醒候选人确认时间',action:'remind-candidate',primary:true},{label:'查看候选人',action:'open-candidate'}];
  if (reminder.category==='feedback') return [{label:'提醒面试官评价',action:'remind-evaluator',primary:true},{label:'定位到评价',action:'locate'}];
  if (reminder.category==='interview') return [{label:'定位到面试',action:'locate',primary:true},{label:'查看候选人',action:'open-candidate'}];
  if (reminder.category==='offer') return [{label:'发送 Offer',action:'offer',primary:true},{label:'查看候选人',action:'open-candidate'}];
  return [{label:reminder.actionLabel || '查看任务详情',action:'locate',primary:true}];
}
const PRIORITY={urgent:{label:'紧急',cls:'bg-rose-50 text-rose-700 ring-rose-100',icon:'text-rose-600'},high:{label:'重要',cls:'bg-amber-50 text-amber-700 ring-amber-100',icon:'text-amber-600'},normal:{label:'普通',cls:'bg-blue-50 text-blue-700 ring-blue-100',icon:'text-blue-600'}} as const;
export default function InterviewReminderModal({ reminder, queueCount, onClose, onHandle, onSnooze, onQuickAction }: Props) {
  const actions=actionSet(reminder); const priority=PRIORITY[reminder.priority];
  const run=(action:ReminderQuickAction)=>{ if(onQuickAction) onQuickAction(reminder,action); else onHandle(reminder); };
  return <div className="fixed inset-0 z-[520] flex items-center justify-center bg-slate-950/40 p-4 backdrop-blur-sm"><button className="absolute inset-0" onClick={onClose}/><section className="relative w-full max-w-xl overflow-hidden rounded-3xl bg-white shadow-2xl ring-1 ring-slate-200">
    <header className="flex items-start justify-between border-b border-slate-100 px-5 py-4"><div className="flex items-start gap-3"><span className={`flex h-10 w-10 shrink-0 items-center justify-center rounded-2xl bg-slate-50 ${priority.icon}`}>{reminder.priority==='urgent'?<AlertTriangle className="h-5 w-5"/>:<BellRing className="h-5 w-5"/>}</span><div><div className="flex flex-wrap items-center gap-2"><h2 className="text-lg font-black text-slate-950">{reminder.title}</h2><span className={`rounded-full px-2.5 py-1 text-xs font-black ring-1 ${priority.cls}`}>{priority.label}</span></div>{queueCount>1&&<p className="mt-1 text-xs text-slate-400">还有 {queueCount-1} 条待办</p>}</div></div><button onClick={onClose} title="关闭本次弹窗" className="rounded-xl p-2 text-slate-400 hover:bg-slate-100"><X className="h-4 w-4"/></button></header>
    <div className="space-y-4 p-5"><div className="grid gap-2 sm:grid-cols-2"><div className="rounded-2xl bg-slate-50 p-3"><p className="flex items-center gap-1.5 text-xs font-bold text-slate-400"><UserRound className="h-3.5 w-3.5"/>候选人</p><p className="mt-1.5 font-black text-slate-950">{reminder.candidateName}</p><p className="mt-1 text-xs text-slate-500">{reminder.stageLabel}</p></div><div className="rounded-2xl bg-slate-50 p-3"><p className="flex items-center gap-1.5 text-xs font-bold text-slate-400"><BriefcaseBusiness className="h-3.5 w-3.5"/>岗位 / 负责人</p><p className="mt-1.5 font-black text-slate-950">{reminder.positionTitle}</p><p className="mt-1 text-xs text-slate-500">{reminder.ownerName}</p></div></div>
      <div className={`rounded-2xl border p-4 ${reminder.priority==='urgent'?'border-rose-100 bg-rose-50/50':reminder.priority==='high'?'border-amber-100 bg-amber-50/50':'border-blue-100 bg-blue-50/50'}`}><p className="text-xs font-black text-slate-500">现在需要处理</p><p className="mt-1.5 text-base font-black leading-6 text-slate-950">{reminder.todo}</p><p className="mt-2 text-xs font-bold text-slate-600">提醒对象：{reminder.remindTarget}</p></div>
      {reminder.interviewTime&&<div className="flex items-center gap-2 rounded-xl border border-slate-200 px-3 py-2.5 text-sm text-slate-600"><CalendarClock className="h-4 w-4 text-blue-500"/><span>面试时间：<b className="text-slate-900">{reminder.interviewTime}</b></span></div>}
    </div>
    <footer className="border-t border-slate-100 bg-slate-50/70 px-5 py-4"><div className="flex flex-wrap items-center gap-2"><button onClick={onClose} className="h-10 rounded-xl border border-slate-200 bg-white px-4 text-sm font-bold text-slate-600">关闭</button><button onClick={()=>onSnooze(reminder,30)} className="h-10 rounded-xl border border-slate-200 bg-white px-4 text-sm font-bold text-slate-600">30分钟后提醒</button><div className="ml-auto flex flex-wrap justify-end gap-2">{actions.map(item=><button key={item.action} onClick={()=>run(item.action)} className={`h-10 rounded-xl px-4 text-sm font-black ${item.primary?'bg-blue-600 text-white hover:bg-blue-700':item.danger?'border border-rose-200 bg-rose-50 text-rose-700':'border border-slate-200 bg-white text-slate-700'}`}>{item.label}</button>)}</div></div></footer>
  </section></div>;
}
