import React, { useMemo, useState } from 'react';
import { CalendarDays, ChevronLeft, ChevronRight, Edit3, MapPin, Plus, Settings2, Trash2, Video } from 'lucide-react';
import { JobPosition } from '../../types';
import { CalendarViewMode, InterviewEvent, InterviewEventType } from './interview-types';

interface InterviewCalendarPageProps {
  events: InterviewEvent[];
  positions: JobPosition[];
  onOpenBookingRule: () => void;
  onOpenScheduleModal: (slot?: { date: string; startTime: string; endTime: string }) => void;
  onOpenEvent: (event: InterviewEvent) => void;
  onEnterInterview: (event: InterviewEvent) => void;
  onEditEvent: (event: InterviewEvent) => void;
  onDeleteEvent: (event: InterviewEvent) => void;
}

const EVENT_STYLE: Record<InterviewEventType, string> = {
  'candidate-interview': 'border-blue-200 bg-blue-50 text-blue-800 hover:bg-blue-100',
  'recruiting-meeting': 'border-violet-200 bg-violet-50 text-violet-800 hover:bg-violet-100',
  'recruiting-task': 'border-amber-200 bg-amber-50 text-amber-800 hover:bg-amber-100',
  'personal-reminder': 'border-teal-200 bg-teal-50 text-teal-800 hover:bg-teal-100'
};
const EVENT_LABEL: Record<InterviewEventType, string> = {
  'candidate-interview': '候选人面试',
  'recruiting-meeting': '历史招聘会议',
  'recruiting-task': '招聘待办',
  'personal-reminder': '个人事项'
};

const START_MINUTES = 8 * 60;
const END_MINUTES = 19 * 60;
const SLOT_MINUTES = 30;
const SLOT_HEIGHT = 30;
const SLOT_TIMES = Array.from({ length: (END_MINUTES - START_MINUTES) / SLOT_MINUTES }, (_, i) => minutesToTime(START_MINUTES + i * SLOT_MINUTES));

function minutesToTime(v: number) { return `${String(Math.floor(v / 60)).padStart(2, '0')}:${String(v % 60).padStart(2, '0')}`; }
function timeMinutes(v: string) { const [h, m] = v.split(':').map(Number); return h * 60 + m; }
function localIso(d: Date) { return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`; }
function parseDate(v: string) { const [y, m, d] = v.split('-').map(Number); return new Date(y, m - 1, d, 12); }
function mondayOf(v: string) { const d = parseDate(v); const w = d.getDay() || 7; d.setDate(d.getDate() - w + 1); return d; }
function getWeek(v: string) {
  const s = mondayOf(v);
  const names = ['周一', '周二', '周三', '周四', '周五', '周六', '周日'];
  return Array.from({ length: 7 }, (_, i) => {
    const d = new Date(s); d.setDate(s.getDate() + i);
    return { date: localIso(d), weekday: names[i], label: `${String(d.getMonth() + 1).padStart(2, '0')}/${String(d.getDate()).padStart(2, '0')}` };
  });
}
function addDays(v: string, count: number) { const d = parseDate(v); d.setDate(d.getDate() + count); return localIso(d); }
function addMonths(v: string, count: number) { const d = parseDate(v); d.setDate(1); d.setMonth(d.getMonth() + count); return localIso(d); }
function formatRange(days: ReturnType<typeof getWeek>) { return `${days[0].date.replaceAll('-', '/')} — ${days[6].date.replaceAll('-', '/')}`; }
function eventPosition(event: InterviewEvent) {
  const top = ((timeMinutes(event.startTime) - START_MINUTES) / SLOT_MINUTES) * SLOT_HEIGHT;
  const height = Math.max(((timeMinutes(event.endTime) - timeMinutes(event.startTime)) / SLOT_MINUTES) * SLOT_HEIGHT, SLOT_HEIGHT);
  return { top, height };
}
function overlap(a: InterviewEvent, b: InterviewEvent) { return a.startTime < b.endTime && a.endTime > b.startTime; }
function layoutEvents(events: InterviewEvent[]) {
  const sorted = [...events].sort((a, b) => a.startTime.localeCompare(b.startTime) || a.endTime.localeCompare(b.endTime));
  const lanes: InterviewEvent[][] = [];
  const raw = sorted.map((event) => {
    let lane = lanes.findIndex((items) => items.every((prev) => !overlap(prev, event)));
    if (lane < 0) { lane = lanes.length; lanes.push([]); }
    lanes[lane].push(event);
    return { event, lane };
  });
  return raw.map((item) => ({
    event: item.event,
    lane: item.lane,
    total: Math.max(1, raw.filter((x) => overlap(x.event, item.event) || x.event.id === item.event.id).reduce((max, x) => Math.max(max, x.lane + 1), 1))
  }));
}
function timeLabel12(value: string) { const [h, m] = value.split(':').map(Number); return `${h > 12 ? h - 12 : h}:${String(m).padStart(2, '0')}`; }
function eventRuntimeStatus(event: InterviewEvent) {
  if (event.status === 'cancelled') return '已取消';
  const start = new Date(`${event.date}T${event.startTime}:00`);
  const end = new Date(`${event.date}T${event.endTime}:00`);
  const now = new Date();
  const finished = event.status === 'completed' || (!Number.isNaN(end.getTime()) && now.getTime() >= end.getTime());
  if (finished) return event.type === 'candidate-interview' ? '面试已结束' : '已完成';
  const running = !Number.isNaN(start.getTime()) && !Number.isNaN(end.getTime()) && now.getTime() >= start.getTime() && now.getTime() < end.getTime();
  if (running) return event.type === 'candidate-interview' ? '面试中' : '进行中';
  return event.type === 'candidate-interview' ? '待面试' : '待开始';
}
function runtimeStatusClass(status:string){return status==='面试已结束'||status==='已完成'?'bg-slate-100 text-slate-600':status==='面试中'||status==='进行中'?'bg-emerald-100 text-emerald-700':'bg-white/75 text-slate-600';}

function EventCard({ event, onOpen, lane = 0, total = 1, wide = false }: { key?: string; event: InterviewEvent; onOpen: (e: InterviewEvent) => void; lane?: number; total?: number; wide?: boolean }) {
  const pos = eventPosition(event); const width = 100 / total; const left = lane * width;
  return <button
    onClick={(e) => { e.stopPropagation(); onOpen(event); }}
    className={`absolute z-20 overflow-hidden rounded-lg border px-2 py-1 text-left shadow-sm transition ${EVENT_STYLE[event.type]}`}
    style={{ top: pos.top, height: pos.height, left: `calc(${left}% + 3px)`, width: `calc(${width}% - 6px)` }}
    title={`${event.startTime}-${event.endTime} ${event.title} · ${eventRuntimeStatus(event)}`}
  >
    <div className="flex items-center justify-between gap-1">
      <span className="truncate text-[8px] font-black">{event.startTime}-{event.endTime}</span>
      {event.conflictOverride ? <span className="shrink-0 rounded bg-amber-100 px-1 py-0.5 text-[6px] font-black text-amber-700">需协调</span> : (wide || pos.height >= 58) && <span className={`shrink-0 rounded px-1 py-0.5 text-[6px] font-bold ${runtimeStatusClass(eventRuntimeStatus(event))}`}>{eventRuntimeStatus(event)}</span>}
    </div>
    <p className={`${pos.height >= 50 ? 'mt-1' : 'mt-0.5'} line-clamp-2 text-[9px] font-black leading-3`}>{event.title}</p>
    {(wide || pos.height >= 82) && event.interviewer && <p className="mt-1 line-clamp-1 text-[7px] opacity-75">{event.interviewer}</p>}
  </button>;
}

function Timeline({ days, events, onOpenScheduleModal, onOpenEvent, dayMode = false }: { days: ReturnType<typeof getWeek>; events: InterviewEvent[]; onOpenScheduleModal: InterviewCalendarPageProps['onOpenScheduleModal']; onOpenEvent: (e: InterviewEvent) => void; dayMode?: boolean }) {
  const visibleDays = dayMode ? [days[0]] : days;
  const grid = dayMode ? 'grid-cols-[68px_minmax(0,1fr)]' : 'grid-cols-[58px_repeat(7,minmax(0,1fr))]';
  const [drag,setDrag]=useState<{date:string;start:number;current:number}|null>(null);
  const finishDrag=(date:string)=>{
    if(!drag||drag.date!==date)return;
    const first=Math.min(drag.start,drag.current);const last=Math.max(drag.start,drag.current);
    const startTime=SLOT_TIMES[first];const endTime=minutesToTime(timeMinutes(SLOT_TIMES[last])+SLOT_MINUTES);
    setDrag(null);onOpenScheduleModal({date,startTime,endTime});
  };
  return <div className="overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-sm select-none">
    <div className={`grid ${grid} border-b border-slate-200 bg-slate-50/90`}>
      <div className="flex h-12 items-center justify-center border-r border-slate-200 text-[8px] font-bold text-slate-400">时间</div>
      {visibleDays.map((day) => <div key={day.date} className="flex h-12 flex-col items-center justify-center border-r border-slate-200 last:border-r-0"><span className="text-[8px] font-bold text-slate-500">{day.weekday}</span><span className="mt-0.5 text-[10px] font-black text-slate-900">{day.label}</span></div>)}
    </div>
    <div className={`grid ${grid}`}>
      <div className="relative border-r border-slate-200 bg-slate-50/30" style={{ height: SLOT_TIMES.length * SLOT_HEIGHT }}>
        {SLOT_TIMES.map((time, i) => <span key={time} className={`absolute left-0 right-0 text-center text-[7px] font-medium text-slate-400 ${i % 2 ? 'opacity-60' : ''}`} style={{ top: i * SLOT_HEIGHT - 4 }}>{time}</span>)}
      </div>
      {visibleDays.map((day) => {
        const dayEvents = events.filter((e) => e.date === day.date && e.status !== 'cancelled');
        const laid = layoutEvents(dayEvents);
        return <div key={day.date} onMouseUp={()=>finishDrag(day.date)} onMouseLeave={()=>{if(drag?.date===day.date)setDrag(null);}} className="relative overflow-visible border-r border-slate-200 last:border-r-0" style={{ height: SLOT_TIMES.length * SLOT_HEIGHT }}>
          {SLOT_TIMES.map((time, i) => {const selected=drag?.date===day.date&&i>=Math.min(drag.start,drag.current)&&i<=Math.max(drag.start,drag.current);return <button key={`${day.date}-${time}`} onMouseDown={(e)=>{e.preventDefault();setDrag({date:day.date,start:i,current:i});}} onMouseEnter={()=>{if(drag?.date===day.date)setDrag({...drag,current:i});}} className={`group/slot absolute left-0 right-0 border-t ${i % 2 === 0 ? 'border-slate-100' : 'border-dashed border-slate-100/70'} text-left transition ${selected?'bg-blue-100/80':'hover:bg-blue-50/40'}`} style={{ top: i * SLOT_HEIGHT, height: SLOT_HEIGHT }}><span className="pointer-events-none absolute right-1.5 top-1 hidden items-center gap-1 rounded-md border border-blue-200 bg-white px-1.5 py-0.5 text-[7px] font-bold text-blue-600 shadow-sm group-hover/slot:inline-flex"><Plus className="h-2.5 w-2.5" />{drag?.date===day.date?'拖拽选择':'新建'}</span></button>})}
          {laid.map(({ event, lane, total }) => <EventCard key={event.id} event={event} lane={lane} total={total} wide={dayMode} onOpen={onOpenEvent} />)}
        </div>;
      })}
    </div>
  </div>;
}

function MonthView({ focusDate, events, onOpenEvent, onOpenScheduleModal }: { focusDate: string; events: InterviewEvent[]; onOpenEvent: (e: InterviewEvent) => void; onOpenScheduleModal: InterviewCalendarPageProps['onOpenScheduleModal'] }) {
  const base = parseDate(focusDate); const y = base.getFullYear(), m = base.getMonth(); const first = new Date(y, m, 1, 12); const offset = (first.getDay() + 6) % 7; const start = new Date(first); start.setDate(first.getDate() - offset);
  const cells = Array.from({ length: 42 }, (_, i) => { const d = new Date(start); d.setDate(start.getDate() + i); return d; });
  return <div className="overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-sm"><div className="grid grid-cols-7 border-b border-slate-200 bg-slate-50/90">{['周一', '周二', '周三', '周四', '周五', '周六', '周日'].map((w) => <div key={w} className="flex h-9 items-center justify-center text-[8px] font-bold text-slate-500">{w}</div>)}</div><div className="grid grid-cols-7">{cells.map((d) => { const date = localIso(d), inMonth = d.getMonth() === m, list = events.filter((e) => e.date === date && e.status !== 'cancelled'); return <button key={date} onClick={() => onOpenScheduleModal({ date, startTime: '10:00', endTime: '10:30' })} className={`group min-h-[82px] border-b border-r border-slate-100 p-1.5 text-left hover:bg-blue-50/30 ${inMonth ? 'bg-white' : 'bg-slate-50/40'}`}><div className="flex items-center justify-between"><span className={`text-[8px] font-bold ${inMonth ? 'text-slate-700' : 'text-slate-300'}`}>{d.getDate()}</span><Plus className="hidden h-3 w-3 text-blue-500 group-hover:block" /></div><div className="mt-1 space-y-1">{list.slice(0, 3).map((event) => <button key={event.id} onClick={(e) => { e.stopPropagation(); onOpenEvent(event); }} className={`block w-full truncate rounded border px-1 py-0.5 text-[6.5px] font-bold ${EVENT_STYLE[event.type]}`}>{timeLabel12(event.startTime)} {event.title} · {eventRuntimeStatus(event)}</button>)}{list.length > 3 && <span className="text-[6px] text-slate-400">+{list.length - 3} 项</span>}</div></button>; })}</div></div>;
}

export default function InterviewCalendarPage({ events, positions, onOpenBookingRule, onOpenScheduleModal, onOpenEvent, onEnterInterview, onEditEvent, onDeleteEvent }: InterviewCalendarPageProps) {
  const [viewMode, setViewMode] = useState<CalendarViewMode>('week');
  const today = useMemo(() => localIso(new Date()), []);
  const [focusDate, setFocusDate] = useState(() => localIso(new Date()));
  const [positionFilter, setPositionFilter] = useState('all');
  const [typeFilter, setTypeFilter] = useState<'all'|'ai'|'hr'|'business'>('all');
  const week = useMemo(() => getWeek(focusDate), [focusDate]);
  const day = useMemo(() => { const d = parseDate(focusDate); return [{ date: focusDate, weekday: ['周日', '周一', '周二', '周三', '周四', '周五', '周六'][d.getDay()], label: `${String(d.getMonth() + 1).padStart(2, '0')}/${String(d.getDate()).padStart(2, '0')}` }]; }, [focusDate]);
  const filtered = useMemo(() => events.filter((e) => { const positionOk=positionFilter === 'all' || e.positionId === positionFilter || e.type !== 'candidate-interview'; if(!positionOk)return false; if(typeFilter==='all')return true; return e.type==='candidate-interview'&&e.interviewStageType===typeFilter; }), [events, positionFilter, typeFilter]);
  const todayEvents = filtered.filter((e) => e.date === today && e.status !== 'cancelled').sort((a, b) => a.startTime.localeCompare(b.startTime));
  const navigate = (direction: number) => setFocusDate(viewMode === 'day' ? addDays(focusDate, direction) : viewMode === 'week' ? addDays(focusDate, direction * 7) : addMonths(focusDate, direction));
  const title = viewMode === 'day' ? focusDate.replaceAll('-', '/') : viewMode === 'week' ? formatRange(week) : `${parseDate(focusDate).getFullYear()}年 ${parseDate(focusDate).getMonth() + 1}月`;

  return <div className="space-y-3">
    <section className="flex flex-col gap-3 rounded-2xl border border-slate-200 bg-white p-3 shadow-sm xl:flex-row xl:items-center xl:justify-between">
      <div className="flex flex-wrap items-center gap-2">
        <div className="inline-flex rounded-lg bg-slate-100 p-1">{(['day', 'week', 'month'] as CalendarViewMode[]).map((mode) => <button key={mode} onClick={() => setViewMode(mode)} className={`h-7 rounded-md px-3 text-[9px] font-bold ${viewMode === mode ? 'bg-white text-blue-600 shadow-sm' : 'text-slate-500'}`}>{mode === 'day' ? '日视图' : mode === 'week' ? '周视图' : '月视图'}</button>)}</div>
        <select value={positionFilter} onChange={(e) => setPositionFilter(e.target.value)} className="h-9 rounded-xl border border-slate-200 bg-white px-2.5 text-[9px] font-semibold text-slate-600"><option value="all">全部岗位</option>{positions.slice(0, 10).map((p) => <option key={p.id} value={p.id}>{p.title}</option>)}</select>
        <select value={typeFilter} onChange={(e) => setTypeFilter(e.target.value as any)} className="h-9 rounded-xl border border-slate-200 bg-white px-2.5 text-[9px] font-semibold text-slate-600"><option value="all">全部面试</option><option value="ai">AI面试</option><option value="hr">HR面试</option><option value="business">业务部门面试</option></select>
      </div>
      <div className="flex items-center gap-2">
        <button onClick={() => onOpenScheduleModal()} className="inline-flex h-9 items-center gap-2 rounded-xl bg-blue-600 px-3 text-[10px] font-bold text-white hover:bg-blue-700"><Plus className="h-3.5 w-3.5" />添加事项</button>
        <button onClick={onOpenBookingRule} className="inline-flex h-9 items-center gap-2 rounded-xl border border-emerald-200 bg-emerald-50 px-3 text-[10px] font-bold text-emerald-700 hover:bg-emerald-100"><Settings2 className="h-3.5 w-3.5" />设置预约规则</button>
      </div>
    </section>

    <section className="flex items-center justify-between rounded-2xl border border-slate-200 bg-white px-3 py-2 shadow-sm">
      <div className="flex items-center gap-1"><button onClick={() => navigate(-1)} className="rounded-lg p-2 text-slate-500 hover:bg-slate-100"><ChevronLeft className="h-4 w-4" /></button><button onClick={() => setFocusDate(today)} className="rounded-lg border border-slate-200 px-3 py-1.5 text-[8px] font-bold text-slate-600">今天</button><button onClick={() => navigate(1)} className="rounded-lg p-2 text-slate-500 hover:bg-slate-100"><ChevronRight className="h-4 w-4" /></button></div>
      <div className="flex items-center gap-2"><CalendarDays className="h-4 w-4 text-blue-600" /><span className="text-[10px] font-black text-slate-900">{title}</span></div>
      <span className="text-[8px] text-slate-400">30 分钟刻度 · 跨时段事件按真实起止时间连续展示</span>
    </section>

    <section className="grid items-start gap-3 xl:grid-cols-[minmax(0,1fr)_330px]">
      <div className="min-w-0">{viewMode === 'month' ? <MonthView focusDate={focusDate} events={filtered} onOpenEvent={onOpenEvent} onOpenScheduleModal={onOpenScheduleModal} /> : <Timeline days={(viewMode === 'day' ? day : week) as ReturnType<typeof getWeek>} events={filtered} onOpenScheduleModal={onOpenScheduleModal} onOpenEvent={onOpenEvent} dayMode={viewMode === 'day'} />}</div>
      <aside className="sticky top-3 rounded-2xl border border-slate-200 bg-white p-4 shadow-sm">
        <div className="flex items-center justify-between"><div><p className="text-xs font-black text-slate-900">今日安排</p><p className="mt-0.5 text-[8px] text-slate-400">候选人面试 + 个人事项</p></div><span className="rounded-full bg-blue-50 px-2 py-1 text-[8px] font-bold text-blue-600">{todayEvents.length} 项</span></div>
        <div className="mt-3 space-y-2">{todayEvents.length === 0 && <p className="rounded-xl bg-slate-50 p-4 text-center text-[9px] text-slate-400">今日暂无安排</p>}{todayEvents.map((event) => <div key={event.id} className="rounded-xl border border-slate-100 p-2.5 hover:border-blue-100 hover:bg-blue-50/20"><button onClick={() => onOpenEvent(event)} className="flex w-full items-start gap-2 text-left"><span className="min-w-[62px] text-[9px] font-black text-slate-900">{event.startTime}-{event.endTime}</span><span className="min-w-0 flex-1"><span className="block truncate text-[9px] font-black text-slate-800">{event.title}</span><span className="mt-0.5 block truncate text-[7px] text-slate-400">{eventRuntimeStatus(event)} · {event.interviewer || event.tag || event.location || 'HR日程'}{event.conflictOverride?' · 需协调':''}</span></span></button><div className="mt-2 flex gap-1.5">{event.type === 'candidate-interview' ? (eventRuntimeStatus(event)==='面试已结束'?<button disabled className="inline-flex h-7 flex-1 items-center justify-center rounded-lg bg-slate-100 text-[8px] font-bold text-slate-500">面试已结束</button>:(event.meetingMode==='offline'||event.location?.includes('线下'))?<button onClick={() => onOpenEvent(event)} className="inline-flex h-7 flex-1 items-center justify-center gap-1 rounded-lg border border-amber-200 bg-amber-50 text-[8px] font-bold text-amber-700"><MapPin className="h-3 w-3" />线下面试</button>:<button onClick={() => onEnterInterview(event)} className="inline-flex h-7 flex-1 items-center justify-center gap-1 rounded-lg bg-blue-600 text-[8px] font-bold text-white"><Video className="h-3 w-3" />{event.interviewStageType==='ai'?'进入 AI 观察':eventRuntimeStatus(event)==='面试中'?'进入面试':'设备检测'}</button>) : event.createdByCurrentHr !== false && <><button onClick={() => onEditEvent(event)} className="inline-flex h-7 flex-1 items-center justify-center gap-1 rounded-lg border border-slate-200 text-[8px] font-bold text-slate-600"><Edit3 className="h-3 w-3" />编辑</button><button onClick={() => onDeleteEvent(event)} className="inline-flex h-7 items-center justify-center gap-1 rounded-lg border border-rose-200 px-2 text-[8px] font-bold text-rose-600"><Trash2 className="h-3 w-3" />删除</button></>}</div></div>)}</div>
        <div className="mt-4 rounded-xl bg-slate-50 p-3 text-[8px] leading-5 text-slate-500">点击空白时间默认创建30分钟事项，也可按住并上下拖拽选择连续时间段；线下面试显示地址，在线视频可直接进入设备检测。</div>
      </aside>
    </section>
  </div>;
}
