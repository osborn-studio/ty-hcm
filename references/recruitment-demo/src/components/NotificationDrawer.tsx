import React, { useMemo, useState } from 'react';
import {
  X,
  Bell,
  Sparkles,
  AlertTriangle,
  AlertCircle,
  CheckCircle2,
  RefreshCw,
  ShieldCheck,
  Check,
  Clock,
  ChevronDown,
  ChevronUp,
  Layers,
  ArrowRight,
  Settings2
} from 'lucide-react';

export interface NotificationItem {
  id: string;
  type:
    | 'ai_score'
    | 'duplicate'
    | 'parse_failed'
    | 'high_match'
    | 'status_change'
    | 'sync_success'
    | 'sync_failed'
    | 'sync_progress'
    | 'bulk_import'
    | 'talent_ai'
    | 'interview_reminder'
    | 'workflow_todo';
  title: string;
  description: string;
  time: string;
  isRead: boolean;
  payload?: {
    route?: string;
    candidateId?: string;
    reminderId?: string;
    priority?: 'urgent' | 'high' | 'normal';
    category?: string;
    progress?: number;
    statusLabel?: string;
    actionLabel?: string;
    tab?: 'all' | 'success' | 'parsing' | 'exceptions';
    filter?: { type: string; value: string };
    detailRows?: Array<{ label: string; value: string }>;
    items?: Array<{ name: string; status: string; progress?: number }>;
    [key: string]: any;
  };
}

interface NotificationDrawerProps {
  isOpen: boolean;
  onClose: () => void;
  notifications: NotificationItem[];
  onMarkRead: (id: string) => void;
  onMarkAllRead: () => void;
  onNotificationClick: (notif: NotificationItem) => void;
  onSettings?: () => void;
  settingsLabel?: string;
}

function iconClass(type: NotificationItem['type']) {
  if (type === 'ai_score' || type === 'high_match' || type === 'talent_ai') return 'bg-blue-50 text-blue-600';
  if (type === 'duplicate' || type === 'sync_failed') return 'bg-rose-50 text-rose-600';
  if (type === 'parse_failed') return 'bg-amber-50 text-amber-600';
  if (type === 'sync_success') return 'bg-emerald-50 text-emerald-600';
  if (type === 'sync_progress' || type === 'bulk_import') return 'bg-sky-50 text-sky-600';
  if (type === 'interview_reminder') return 'bg-violet-50 text-violet-600';
  return 'bg-slate-50 text-slate-600';
}

function NotificationIcon({ type }: { type: NotificationItem['type'] }) {
  if (type === 'ai_score' || type === 'high_match' || type === 'talent_ai') return <Sparkles className="h-4.5 w-4.5" />;
  if (type === 'duplicate' || type === 'sync_failed') return <AlertTriangle className="h-4.5 w-4.5" />;
  if (type === 'parse_failed') return <AlertCircle className="h-4.5 w-4.5" />;
  if (type === 'status_change' || type === 'sync_success') return <CheckCircle2 className="h-4.5 w-4.5" />;
  if (type === 'sync_progress') return <RefreshCw className="h-4.5 w-4.5 animate-spin" />;
  if (type === 'bulk_import') return <Layers className="h-4.5 w-4.5" />;
  if (type === 'interview_reminder') return <Clock className="h-4.5 w-4.5" />;
  if (type === 'workflow_todo') return <Bell className="h-4.5 w-4.5" />;
  return <ShieldCheck className="h-4.5 w-4.5" />;
}

export default function NotificationDrawer({
  isOpen,
  onClose,
  notifications,
  onMarkRead,
  onMarkAllRead,
  onNotificationClick,
  onSettings,
  settingsLabel = '提醒设置'
}: NotificationDrawerProps) {
  const [expandedId, setExpandedId] = useState<string>('');
  const unreadCount = useMemo(() => notifications.filter(item => !item.isRead).length, [notifications]);
  if (!isOpen) return null;

  return (
    <div className="fixed inset-0 z-[240] flex items-center justify-end bg-slate-950/35 backdrop-blur-[2px] select-none animate-fade-in">
      <div className="flex h-full w-full max-w-[470px] flex-col border-l border-slate-200 bg-white shadow-2xl animate-slide-in-right">
        <div className="flex items-center justify-between border-b border-slate-200 bg-white px-5 py-4">
          <div className="flex items-center gap-3">
            <div className="flex h-9 w-9 items-center justify-center rounded-xl bg-blue-600 text-white shadow-sm">
              <Bell className="h-4 w-4" />
            </div>
            <div>
              <div className="flex items-center gap-2">
                <h3 className="text-sm font-black text-slate-950">提醒中心</h3>
                {unreadCount > 0 && <span className="rounded-full bg-rose-50 px-2 py-0.5 text-[11px] font-black text-rose-600">{unreadCount} 未读</span>}
              </div>
              <p className="mt-0.5 text-[11px] font-medium text-slate-400">任务与待办统一收口</p>
            </div>
          </div>
          <div className="flex items-center gap-2">
            <button onClick={onMarkAllRead} disabled={unreadCount === 0} className="inline-flex h-8 items-center gap-1 rounded-lg px-2.5 text-xs font-bold text-blue-600 transition hover:bg-blue-50 disabled:text-slate-300">
              <Check className="h-3.5 w-3.5" />全部已读
            </button>
            {onSettings && (
              <button onClick={onSettings} title={settingsLabel} aria-label={settingsLabel} className="inline-flex h-8 w-8 items-center justify-center rounded-lg text-slate-500 transition hover:bg-slate-100 hover:text-blue-600">
                <Settings2 className="h-4 w-4" />
              </button>
            )}
            <button onClick={onClose} className="rounded-lg p-2 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700"><X className="h-4.5 w-4.5" /></button>
          </div>
        </div>

        <div className="flex-1 space-y-2.5 overflow-y-auto bg-slate-50/60 p-4">
          {notifications.map(notif => {
            const isExpanded = expandedId === notif.id;
            const progress = typeof notif.payload?.progress === 'number' ? Math.max(0, Math.min(100, notif.payload.progress)) : null;
            const priority = notif.payload?.priority;
            const priorityLabel = priority === 'urgent' ? '紧急' : priority === 'high' ? '重要' : priority === 'normal' ? '普通' : '';
            return (
              <article key={notif.id} className={`relative overflow-hidden rounded-2xl border bg-white transition ${notif.isRead ? 'border-slate-200' : 'border-blue-200 shadow-[0_6px_18px_rgba(37,99,235,0.07)]'}`}>
                {!notif.isRead && <span className="absolute right-4 top-4 h-2.5 w-2.5 rounded-full bg-rose-500 ring-2 ring-white" />}
                <button
                  type="button"
                  onClick={() => {
                    if (!notif.isRead) onMarkRead(notif.id);
                    setExpandedId(prev => prev === notif.id ? '' : notif.id);
                  }}
                  className="flex w-full gap-3 p-4 text-left"
                >
                  <span className={`flex h-9 w-9 shrink-0 items-center justify-center rounded-xl ${iconClass(notif.type)}`}><NotificationIcon type={notif.type} /></span>
                  <span className="min-w-0 flex-1 pr-4">
                    <span className="flex items-center gap-2">
                      <span className={`truncate text-sm ${notif.isRead ? 'font-bold text-slate-700' : 'font-black text-slate-950'}`}>{notif.title}</span>
                      {priorityLabel && <span className={`shrink-0 rounded-full px-2 py-0.5 text-[10px] font-black ${priority === 'urgent' ? 'bg-rose-50 text-rose-700' : priority === 'high' ? 'bg-amber-50 text-amber-700' : 'bg-blue-50 text-blue-700'}`}>{priorityLabel}</span>}
                    </span>
                    <span className="mt-1.5 block text-xs font-medium leading-5 text-slate-500">{notif.description}</span>
                    {progress !== null && (
                      <span className="mt-3 block">
                        <span className="mb-1 flex items-center justify-between text-[11px] font-bold text-slate-500"><span>{notif.payload?.statusLabel || '处理中'}</span><span>{progress}%</span></span>
                        <span className="block h-1.5 overflow-hidden rounded-full bg-slate-100"><span className="block h-full rounded-full bg-blue-600 transition-all" style={{ width: `${progress}%` }} /></span>
                      </span>
                    )}
                    <span className="mt-2.5 flex items-center gap-1 text-[11px] font-semibold text-slate-400"><Clock className="h-3 w-3" />{notif.time}<span className="ml-auto inline-flex items-center gap-1 text-blue-600">{isExpanded ? '收起' : '详情'}{isExpanded ? <ChevronUp className="h-3 w-3" /> : <ChevronDown className="h-3 w-3" />}</span></span>
                  </span>
                </button>

                {isExpanded && (
                  <div className="border-t border-slate-100 bg-slate-50/65 px-4 py-3.5">
                    {notif.payload?.detailRows && notif.payload.detailRows.length > 0 && (
                      <div className="grid grid-cols-2 gap-2">
                        {notif.payload.detailRows.map((row, index) => <div key={`${row.label}-${index}`} className="rounded-xl border border-slate-200 bg-white px-3 py-2"><p className="text-[10px] font-bold text-slate-400">{row.label}</p><p className="mt-1 text-xs font-black leading-5 text-slate-700">{row.value}</p></div>)}
                      </div>
                    )}
                    {notif.payload?.items && notif.payload.items.length > 0 && (
                      <div className="mt-2 space-y-1.5">
                        {notif.payload.items.map((item, index) => <div key={`${item.name}-${index}`} className="rounded-xl border border-slate-200 bg-white px-3 py-2"><div className="flex items-center justify-between gap-3"><span className="truncate text-xs font-bold text-slate-700">{item.name}</span><span className="shrink-0 text-[11px] font-black text-slate-500">{item.status}</span></div>{typeof item.progress === 'number' && <div className="mt-1.5 h-1 overflow-hidden rounded-full bg-slate-100"><div className="h-full rounded-full bg-blue-500" style={{ width: `${Math.max(0, Math.min(100, item.progress))}%` }} /></div>}</div>)}
                      </div>
                    )}
                    <div className="mt-3 flex items-center justify-between gap-3">
                      <p className="text-[11px] leading-5 text-slate-400">按钮文案会明确告知即将进入的页面或执行的动作。</p>
                      <button onClick={() => onNotificationClick(notif)} className="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-xl bg-blue-600 px-3.5 text-xs font-black text-white shadow-sm transition hover:bg-blue-700">{notif.payload?.actionLabel || '查看任务详情'}<ArrowRight className="h-3.5 w-3.5" /></button>
                    </div>
                  </div>
                )}
              </article>
            );
          })}

          {notifications.length === 0 && <div className="py-24 text-center text-slate-400"><Bell className="mx-auto h-9 w-9 text-slate-200" /><p className="mt-3 text-xs font-bold">暂无提醒</p></div>}
        </div>

        <div className="flex items-center justify-between border-t border-slate-200 bg-white px-5 py-3.5">
          <span className="text-[11px] font-medium text-slate-400">红点表示未读</span>
          <button onClick={onClose} className="h-9 rounded-xl border border-slate-200 bg-white px-4 text-xs font-bold text-slate-700 transition hover:bg-slate-50">完成</button>
        </div>
      </div>
    </div>
  );
}
