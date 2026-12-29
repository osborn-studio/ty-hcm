/* 招聘演示副本，已适配虚构数据与本地运行。 */
import React, { useEffect, useMemo, useState } from 'react';
import { CheckCircle2, Clock3, Filter, Search, UserRoundCog, Workflow, AlertTriangle } from 'lucide-react';
import {
  INTERVIEW_PROCESS_LOG_CHANGED_EVENT,
  InterviewProcessLogEntry,
  InterviewProcessLogSource,
  readInterviewProcessLogs
} from './interview-process-log';

const sourceMeta: Record<InterviewProcessLogSource, { label: string; className: string; icon: React.ComponentType<{className?: string}> }> = {
  manual: { label: '人工操作', className: 'border-blue-200 bg-blue-50 text-blue-700', icon: UserRoundCog },
  ai: { label: '系统', className: 'border-slate-200 bg-slate-50 text-slate-600', icon: Workflow },
  workflow: { label: '系统', className: 'border-slate-200 bg-slate-50 text-slate-600', icon: Workflow },
  system: { label: '系统', className: 'border-slate-200 bg-slate-50 text-slate-600', icon: Workflow }
};

const statusMeta = {
  success: { label: '已执行', className: 'bg-emerald-50 text-emerald-700', icon: CheckCircle2 },
  waiting: { label: '等待', className: 'bg-amber-50 text-amber-700', icon: Clock3 },
  warning: { label: '需关注', className: 'bg-rose-50 text-rose-700', icon: AlertTriangle },
  info: { label: '记录', className: 'bg-slate-100 text-slate-600', icon: Workflow }
} as const;

function formatTime(value: string) {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString('zh-CN', { hour12: false });
}

export default function InterviewProcessLogPanel() {
  const [logs, setLogs] = useState<InterviewProcessLogEntry[]>(() => readInterviewProcessLogs());
  const [source, setSource] = useState<'all' | 'manual' | 'system'>('all');
  const [keyword, setKeyword] = useState('');
  const [expanded, setExpanded] = useState<string | null>(null);

  useEffect(() => {
    const sync = () => setLogs(readInterviewProcessLogs());
    window.addEventListener(INTERVIEW_PROCESS_LOG_CHANGED_EVENT, sync);
    window.addEventListener('storage', sync);
    return () => {
      window.removeEventListener(INTERVIEW_PROCESS_LOG_CHANGED_EVENT, sync);
      window.removeEventListener('storage', sync);
    };
  }, []);

  const filtered = useMemo(() => logs.filter(item => {
    if (source === 'manual' && item.source !== 'manual') return false;
    if (source === 'system' && item.source !== 'workflow' && item.source !== 'system') return false;
    if (!keyword.trim()) return true;
    const haystack = `${item.candidateName || ''} ${item.positionTitle || ''} ${item.action} ${item.reason || ''} ${item.detail || ''}`.toLowerCase();
    return haystack.includes(keyword.trim().toLowerCase());
  }), [logs, source, keyword]);

  const counts = useMemo(() => ({
    system: logs.filter(item => item.source === 'workflow' || item.source === 'system').length,
    manual: logs.filter(item => item.source === 'manual').length,
    waiting: logs.filter(item => item.status === 'waiting' || item.status === 'warning').length
  }), [logs]);

  return <div className="space-y-5 text-sm text-slate-700">
    <div className="flex flex-col gap-3 border-b border-slate-100 pb-4 xl:flex-row xl:items-end xl:justify-between">
      <div>
        <div className="flex items-center gap-2"><Workflow className="h-5 w-5 text-violet-600"/><h3 className="text-lg font-black text-slate-950">面试流程日志</h3></div>

      </div>
      <div className="rounded-xl border border-violet-100 bg-violet-50 px-3 py-2 text-xs font-bold text-violet-700">最近 {logs.length} 条流程记录</div>
    </div>

    <div className="grid gap-3 md:grid-cols-3">
      <div className="rounded-2xl border border-emerald-100 bg-emerald-50/60 p-4"><Workflow className="h-5 w-5 text-emerald-600"/><p className="mt-2 text-2xl font-black text-slate-950">{counts.system}</p><p className="mt-1 text-sm font-bold text-slate-600">系统流转</p></div>
      <div className="rounded-2xl border border-blue-100 bg-blue-50/60 p-4"><UserRoundCog className="h-5 w-5 text-blue-600"/><p className="mt-2 text-2xl font-black text-slate-950">{counts.manual}</p><p className="mt-1 text-sm font-bold text-slate-600">人工操作</p></div>
      <div className="rounded-2xl border border-amber-100 bg-amber-50/60 p-4"><Clock3 className="h-5 w-5 text-amber-600"/><p className="mt-2 text-2xl font-black text-slate-950">{counts.waiting}</p><p className="mt-1 text-sm font-bold text-slate-600">等待 / 需关注</p></div>
    </div>

    <div className="flex flex-col gap-3 rounded-2xl border border-slate-200 bg-slate-50/60 p-3 lg:flex-row lg:items-center">
      <label className="flex h-11 flex-1 items-center gap-2 rounded-xl border border-slate-200 bg-white px-3"><Search className="h-4 w-4 text-slate-400"/><input value={keyword} onChange={e=>setKeyword(e.target.value)} placeholder="搜索候选人、岗位、动作或原因" className="min-w-0 flex-1 bg-transparent text-sm outline-none"/></label>
      <div className="flex flex-wrap items-center gap-2"><Filter className="h-4 w-4 text-slate-400"/>{(['all','system','manual'] as const).map(value => <button key={value} onClick={()=>setSource(value)} className={`rounded-xl border px-3 py-2 text-xs font-bold ${source===value?'border-slate-900 bg-slate-900 text-white':'border-slate-200 bg-white text-slate-600 hover:bg-slate-50'}`}>{value==='all'?'全部':value==='system'?'系统流转':sourceMeta[value].label}</button>)}</div>
    </div>

    <div className="overflow-hidden rounded-2xl border border-slate-200 bg-white">
      <div className="overflow-x-auto">
        <table className="w-full min-w-[1050px] text-left text-sm">
          <thead className="border-b border-slate-100 bg-slate-50 text-xs font-black text-slate-500"><tr><th className="px-4 py-3">时间</th><th className="px-4 py-3">来源</th><th className="px-4 py-3">候选人 / 岗位</th><th className="px-4 py-3">执行动作</th><th className="px-4 py-3">流程变化</th><th className="px-4 py-3">结果</th><th className="px-4 py-3 text-right">说明</th></tr></thead>
          <tbody className="divide-y divide-slate-100">{filtered.map(item => {
            const sourceInfo = sourceMeta[item.source]; const SourceIcon = sourceInfo.icon;
            const statusInfo = statusMeta[item.status]; const StatusIcon = statusInfo.icon;
            return <React.Fragment key={item.id}>
              <tr className="hover:bg-slate-50/70">
                <td className="whitespace-nowrap px-4 py-3 text-xs text-slate-500">{formatTime(item.createdAt)}</td>
                <td className="px-4 py-3"><span className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-bold ${sourceInfo.className}`}><SourceIcon className="h-3.5 w-3.5"/>{sourceInfo.label}</span>{item.runId&&<p className="mt-1 text-xs text-slate-400">{item.runId}</p>}</td>
                <td className="px-4 py-3"><p className="font-black text-slate-900">{item.candidateName || '系统任务'}</p><p className="mt-1 max-w-[240px] truncate text-xs text-slate-500">{item.positionTitle || item.actor || '—'}</p></td>
                <td className="px-4 py-3 font-bold text-slate-800">{item.action}</td>
                <td className="px-4 py-3">{item.fromStage||item.toStage?<div className="flex items-center gap-2 text-xs font-bold"><span className="rounded-lg bg-slate-100 px-2 py-1 text-slate-600">{item.fromStage||'—'}</span><span className="text-slate-300">→</span><span className="rounded-lg bg-blue-50 px-2 py-1 text-blue-700">{item.toStage||'—'}</span></div>:<span className="text-slate-300">—</span>}</td>
                <td className="px-4 py-3"><span className={`inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-xs font-bold ${statusInfo.className}`}><StatusIcon className="h-3.5 w-3.5"/>{statusInfo.label}</span></td>
                <td className="px-4 py-3 text-right"><button onClick={()=>setExpanded(expanded===item.id?null:item.id)} className="rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-bold text-slate-600">{expanded===item.id?'收起':'查看详情'}</button></td>
              </tr>
              {expanded===item.id&&<tr><td colSpan={7} className="bg-slate-50 px-4 py-4"><div className="grid gap-3 md:grid-cols-2"><div className="rounded-xl border border-violet-100 bg-white p-3"><p className="text-xs font-black text-violet-700">为什么执行 / 暂停</p><p className="mt-2 text-sm leading-6 text-slate-700">{item.reason || '该动作由用户直接触发。'}</p></div><div className="rounded-xl border border-slate-200 bg-white p-3"><p className="text-xs font-black text-slate-700">执行结果</p><p className="mt-2 text-sm leading-6 text-slate-600">{item.detail || '已记录本次流程动作。'}</p></div></div></td></tr>}
            </React.Fragment>;
          })}</tbody>
        </table>
      </div>
      {filtered.length===0&&<div className="p-12 text-center text-sm text-slate-400">当前筛选条件下暂无流程日志</div>}
    </div>
  </div>;
}
