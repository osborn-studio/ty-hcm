import React, { useEffect, useMemo, useState } from 'react';
import { Bot, CheckCircle2, FileCheck2, Send, ShieldCheck } from 'lucide-react';
import { JobPosition } from '../../types';
import { appendInterviewProcessLog } from './interview-process-log';

type AutoConfig = {
  enabled: boolean;
  autoAiInvite: boolean;
  autoBusinessPush: boolean;
  autoOffer: boolean;
  autoRejectNotice: boolean;
};
type AutoConfigStore = Record<string, AutoConfig>;

export const AUTO_CONFIG_STORAGE_KEY = 's_ai_auto_flow_configs_v1';
const POSITIONS_STORAGE_KEY = 's_positions';

function defaultConfig(): AutoConfig {
  return { enabled: true, autoAiInvite: true, autoBusinessPush: true, autoOffer: true, autoRejectNotice: true };
}
function readStore(): AutoConfigStore {
  try { return JSON.parse(localStorage.getItem(AUTO_CONFIG_STORAGE_KEY) || '{}') as AutoConfigStore; } catch { return {}; }
}
function readPositions(): JobPosition[] {
  try { return JSON.parse(localStorage.getItem(POSITIONS_STORAGE_KEY) || '[]') as JobPosition[]; } catch { return []; }
}

export default function AiAutomationSettingsPanel({ compact = false }: { compact?: boolean }) {
  const [configs, setConfigs] = useState<AutoConfigStore>(() => readStore());
  const [positions, setPositions] = useState<JobPosition[]>(() => readPositions());
  const [positionId, setPositionId] = useState('');
  const [toast, setToast] = useState('');

  useEffect(() => {
    const sync = () => setPositions(readPositions());
    window.addEventListener('storage', sync);
    window.addEventListener('s-positions:changed', sync as EventListener);
    return () => { window.removeEventListener('storage', sync); window.removeEventListener('s-positions:changed', sync as EventListener); };
  }, []);
  useEffect(() => { if (!positionId && positions[0]) setPositionId(positions[0].id); }, [positions, positionId]);

  const position = useMemo(() => positions.find(item => item.id === positionId) || positions[0], [positions, positionId]);
  const key = position?.id || 'default';
  const value = configs[key] || defaultConfig();

  const patch = (next: Partial<AutoConfig>) => {
    const updated = { ...value, ...next };
    const store = { ...configs, [key]: updated };
    setConfigs(store);
    localStorage.setItem(AUTO_CONFIG_STORAGE_KEY, JSON.stringify(store));
    window.dispatchEvent(new CustomEvent('s-ai-auto-config:changed'));
    appendInterviewProcessLog({
      source: 'manual', status: 'info', action: '修改 AI 推进规则', positionTitle: position?.title || '默认岗位',
      reason: 'HR 在面试记录页面调整岗位级 AI 规则。',
      detail: Object.entries(next).map(([field, val]) => `${field}=${String(val)}`).join('；'), actor: 'HR'
    });
    setToast('已保存');
  };

  const rules = [
    { field: 'autoAiInvite' as const, icon: Send, title: 'AI面试邀约', desc: '进入 AI 面试后自动发选时链接' },
    { field: 'autoBusinessPush' as const, icon: FileCheck2, title: '推送业务部门', desc: '人工通过后生成业务简历筛选待办' },
    { field: 'autoOffer' as const, icon: CheckCircle2, title: 'Offer处理', desc: '进入 Offer 且前置结论通过时自动执行' },
    { field: 'autoRejectNotice' as const, icon: ShieldCheck, title: '淘汰通知', desc: '明确淘汰后自动通知候选人' }
  ];

  return <div className={`text-sm text-slate-700 ${compact ? 'space-y-4' : 'space-y-5'}`}>
    <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <div className="flex items-center gap-2"><Bot className="h-5 w-5 text-violet-600"/><h3 className="text-lg font-black text-slate-950">AI推进规则</h3></div>
      </div>
      <select value={positionId} onChange={e=>setPositionId(e.target.value)} className="h-10 min-w-[260px] rounded-xl border border-slate-200 bg-white px-3 text-sm font-bold text-slate-700">
        {positions.length ? positions.map(item=><option key={item.id} value={item.id}>{item.title}</option>) : <option value="">暂无岗位</option>}
      </select>
    </div>

    <div className="flex items-center justify-between rounded-2xl border border-violet-100 bg-violet-50/50 px-4 py-3">
      <div><p className="font-black text-slate-950">当前岗位启用 AI 推进</p></div>
      <button disabled={!position} onClick={()=>patch({enabled:!value.enabled})} className={`h-9 rounded-xl px-4 text-sm font-black ${value.enabled?'bg-violet-600 text-white':'bg-white text-slate-500 ring-1 ring-slate-200'} disabled:opacity-40`}>{value.enabled?'已开启':'已关闭'}</button>
    </div>

    <div className="grid gap-2 sm:grid-cols-2">
      {rules.map(({field,icon:Icon,title,desc})=>{const checked=Boolean(value[field]);return <button key={field} disabled={!position||!value.enabled} onClick={()=>patch({[field]:!checked} as Partial<AutoConfig>)} className={`flex items-center gap-3 rounded-2xl border p-3 text-left transition ${checked?'border-violet-200 bg-violet-50/40':'border-slate-200 bg-white'} disabled:opacity-40`}>
        <span className={`flex h-9 w-9 shrink-0 items-center justify-center rounded-xl ${checked?'bg-violet-600 text-white':'bg-slate-100 text-slate-400'}`}><Icon className="h-4 w-4"/></span>
        <span className="min-w-0 flex-1"><b className="block text-sm text-slate-900">{title}</b></span>
        <span className={`h-5 w-9 shrink-0 rounded-full p-0.5 ${checked?'bg-violet-600':'bg-slate-200'}`}><span className={`block h-4 w-4 rounded-full bg-white transition ${checked?'translate-x-4':''}`}/></span>
      </button>;})}
    </div>

    {toast&&<button onClick={()=>setToast('')} className="fixed bottom-6 right-6 z-[620] rounded-2xl bg-slate-950 px-4 py-3 text-sm font-bold text-white shadow-2xl">{toast}</button>}
  </div>;
}
