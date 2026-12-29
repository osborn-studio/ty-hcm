import React from 'react';
import { RefreshCw, ShieldCheck, SlidersHorizontal, UsersRound } from 'lucide-react';

interface AiControlRibbonProps {
  mode: 'manual' | 'auto';
  waiting: number;
  feedback: number;
  completed: number;
  onRun: () => void;
  onRules: () => void;
}

export default function AiControlRibbon({ waiting, feedback, completed, onRun, onRules }: AiControlRibbonProps) {
  return (
    <section className="ai-control-ribbon is-manual">
      <div className="ai-control-main">
        <span className="ai-control-icon"><UsersRound className="h-4 w-4"/></span>
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <b className="text-sm font-black text-slate-950">面试协作</b>
            <span className="ai-control-state"><span className="ai-pulse-dot"/>团队处理</span>
          </div>
          <div className="mt-2 flex flex-wrap items-center gap-1.5 text-[11px] font-bold text-slate-500">
            {['发邀约','统一排期','多人面试','提交评价'].map(step => <span key={step} className="ai-flow-chip">{step}</span>)}
          </div>
        </div>
      </div>

      <div className="ai-control-metrics">
        <div><span>待处理</span><b>{waiting}</b></div>
        <div><span>待人工</span><b>{feedback}</b></div>
        <div><span>已完成</span><b>{completed}</b></div>
      </div>

      <div className="ai-control-actions">
        <span className="ai-safe-note"><ShieldCheck className="h-3.5 w-3.5"/>招聘团队确认</span>
        <button type="button" onClick={onRun} className="ai-primary-action" title="刷新面试待办"><RefreshCw className="h-3.5 w-3.5"/>刷新待办</button>
        <button type="button" onClick={onRules} className="ai-secondary-action" title="设置提醒规则"><SlidersHorizontal className="h-3.5 w-3.5"/>提醒设置</button>
      </div>
    </section>
  );
}
