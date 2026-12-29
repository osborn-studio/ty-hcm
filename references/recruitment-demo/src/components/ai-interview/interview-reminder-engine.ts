import { Candidate, JobPosition } from '../../types';
import { InterviewEvent, InterviewRecord } from './interview-types';
import { broadStageFromLabel, findCandidatePosition, getPositionFlow, initialStageLabel } from './interview-flow-utils';

export type ReminderPriority = 'urgent' | 'high' | 'normal';
export type ReminderCategory = 'interview' | 'todo' | 'feedback' | 'decision' | 'offer' | 'onboarding';
export type ReminderOwnerRole = 'HR' | 'AI' | '业务部门' | '面试官' | '候选人';
export type ReminderSource = 'manual' | 'ai' | 'workflow';

export interface InterviewReminderRuleConfig {
  enabled: boolean;
  popupEnabled: boolean;
  hrScreeningHours: number;
  candidateConfirmHours: number;
  businessReviewHours: number;
  feedbackHours: number;
  offerHours: number;
  onboardingHours: number;
  repeatHours: number;
  interviewOffsetsMinutes: number[];
  /** 自动弹窗范围：默认仅紧急提醒自动弹出；其余保留在待办列表。 */
  autoPopupPriority: 'urgent' | 'high' | 'all';
  /** 用户关闭自动弹窗后，多久再允许自动弹出下一条。 */
  popupCooldownMinutes: number;
  /** HR可维护的面试提醒模板。 */
  interviewReminderTemplate: string;
}

export interface InterviewReminderItem {
  id: string;
  category: ReminderCategory;
  priority: ReminderPriority;
  title: string;
  candidateId: string;
  candidateName: string;
  positionTitle: string;
  stageLabel: string;
  ownerRole: ReminderOwnerRole;
  ownerName: string;
  todo: string;
  remindTarget: string;
  reason: string;
  triggerAt: string;
  dueAt?: string;
  interviewTime?: string;
  source: ReminderSource;
  route: 'records' | 'calendar' | 'candidate';
  actionLabel: string;
  statusText: string;
}

export interface ReminderStateEntry {
  status?: 'open' | 'resolved' | 'snoozed';
  snoozeUntil?: string;
  resolvedAt?: string;
  lastPopupAt?: string;
}

export type ReminderStateStore = Record<string, ReminderStateEntry>;

export interface CandidatePipelineSnapshot {
  stage?: string;
  stageLabel?: string;
  updatedAt?: string;
  note?: string;
}

export const INTERVIEW_REMINDER_CONFIG_STORAGE_KEY = 's_ai_interview_reminder_config_v1';
export const INTERVIEW_REMINDER_STATE_STORAGE_KEY = 's_ai_interview_reminder_state_v1';
export const INTERVIEW_REMINDER_CHANGED_EVENT = 's-ai-interview:reminders-changed';

export const DEFAULT_INTERVIEW_REMINDER_CONFIG: InterviewReminderRuleConfig = {
  enabled: true,
  popupEnabled: true,
  hrScreeningHours: 24,
  candidateConfirmHours: 12,
  businessReviewHours: 12,
  feedbackHours: 4,
  offerHours: 8,
  onboardingHours: 24,
  repeatHours: 4,
  interviewOffsetsMinutes: [1440, 60, 10],
  autoPopupPriority: 'urgent',
  popupCooldownMinutes: 30,
  interviewReminderTemplate: '您好{候选人}，您预约的{岗位}{面试轮次}将于{面试时间}开始，请提前做好准备。'
};

function canUseStorage() {
  return typeof window !== 'undefined' && typeof window.localStorage !== 'undefined';
}

export function readInterviewReminderConfig(): InterviewReminderRuleConfig {
  if (!canUseStorage()) return DEFAULT_INTERVIEW_REMINDER_CONFIG;
  try {
    const raw = window.localStorage.getItem(INTERVIEW_REMINDER_CONFIG_STORAGE_KEY);
    if (!raw) return DEFAULT_INTERVIEW_REMINDER_CONFIG;
    const parsed = JSON.parse(raw) as Partial<InterviewReminderRuleConfig>;
    return {
      ...DEFAULT_INTERVIEW_REMINDER_CONFIG,
      ...parsed,
      interviewOffsetsMinutes: Array.isArray(parsed.interviewOffsetsMinutes) && parsed.interviewOffsetsMinutes.length
        ? parsed.interviewOffsetsMinutes.map(Number).filter(Number.isFinite).slice(0,3)
        : DEFAULT_INTERVIEW_REMINDER_CONFIG.interviewOffsetsMinutes,
      autoPopupPriority: parsed.autoPopupPriority === 'high' || parsed.autoPopupPriority === 'all' ? parsed.autoPopupPriority : 'urgent',
      popupCooldownMinutes: Number.isFinite(Number(parsed.popupCooldownMinutes)) ? Math.max(5, Math.min(240, Number(parsed.popupCooldownMinutes))) : DEFAULT_INTERVIEW_REMINDER_CONFIG.popupCooldownMinutes,
      interviewReminderTemplate: typeof parsed.interviewReminderTemplate === 'string' && parsed.interviewReminderTemplate.trim() ? parsed.interviewReminderTemplate : DEFAULT_INTERVIEW_REMINDER_CONFIG.interviewReminderTemplate
    };
  } catch {
    return DEFAULT_INTERVIEW_REMINDER_CONFIG;
  }
}

export function writeInterviewReminderConfig(value: InterviewReminderRuleConfig) {
  if (!canUseStorage()) return;
  window.localStorage.setItem(INTERVIEW_REMINDER_CONFIG_STORAGE_KEY, JSON.stringify(value));
  window.dispatchEvent(new CustomEvent(INTERVIEW_REMINDER_CHANGED_EVENT));
}

export function readInterviewReminderState(): ReminderStateStore {
  if (!canUseStorage()) return {};
  try { return JSON.parse(window.localStorage.getItem(INTERVIEW_REMINDER_STATE_STORAGE_KEY) || '{}') as ReminderStateStore; }
  catch { return {}; }
}

export function writeInterviewReminderState(value: ReminderStateStore) {
  if (!canUseStorage()) return;
  window.localStorage.setItem(INTERVIEW_REMINDER_STATE_STORAGE_KEY, JSON.stringify(value));
  window.dispatchEvent(new CustomEvent(INTERVIEW_REMINDER_CHANGED_EVENT));
}

export function patchInterviewReminderState(id: string, patch: ReminderStateEntry) {
  const store = readInterviewReminderState();
  const next = { ...store, [id]: { ...store[id], ...patch } };
  writeInterviewReminderState(next);
  return next[id];
}

export function resolveInterviewReminder(id: string) {
  return patchInterviewReminderState(id, { status: 'resolved', resolvedAt: new Date().toISOString(), snoozeUntil: undefined });
}

export function snoozeInterviewReminder(id: string, minutes = 30) {
  const d = new Date(); d.setMinutes(d.getMinutes() + minutes);
  return patchInterviewReminderState(id, { status: 'snoozed', snoozeUntil: d.toISOString() });
}

export function markReminderPopupShown(id: string) {
  return patchInterviewReminderState(id, { status: 'open', lastPopupAt: new Date().toISOString() });
}

export function resetInterviewReminderDemoState() {
  if (!canUseStorage()) return;
  window.localStorage.removeItem(INTERVIEW_REMINDER_STATE_STORAGE_KEY);
  window.localStorage.setItem(INTERVIEW_REMINDER_CONFIG_STORAGE_KEY, JSON.stringify(DEFAULT_INTERVIEW_REMINDER_CONFIG));
  window.dispatchEvent(new CustomEvent(INTERVIEW_REMINDER_CHANGED_EVENT));
}

function parseTime(value?: string) {
  if (!value) return undefined;
  const normalized = value.includes('T') ? value : value.replace(' ', 'T');
  const date = new Date(normalized);
  return Number.isNaN(date.getTime()) ? undefined : date;
}

function plusMinutes(date: Date, minutes: number) {
  return new Date(date.getTime() + minutes * 60_000);
}

function plusHours(date: Date, hours: number) {
  return plusMinutes(date, hours * 60);
}

function iso(date: Date) { return date.toISOString(); }

function latestRecord(candidateId: string, records: InterviewRecord[]) {
  return records
    .filter(item => item.candidateId === candidateId && item.status !== 'cancelled')
    .sort((a,b)=>(b.interviewTime || '').localeCompare(a.interviewTime || ''))[0];
}

function findEvent(record: InterviewRecord | undefined, events: InterviewEvent[]) {
  if (!record) return undefined;
  return events.find(event => event.id === record.eventId)
    || events.find(event => event.candidateId === record.candidateId && `${event.date} ${event.startTime}` === record.interviewTime);
}

function stageOwner(stageLabel: string, record?: InterviewRecord) {
  const broad = broadStageFromLabel(stageLabel);
  if (broad === 'screening') return { ownerRole: 'HR' as const, ownerName: '招聘HR' };
  if (broad === 'ai_interview') return { ownerRole: 'AI' as const, ownerName: record?.interviewer || 'AI 招聘助手' };
  if (broad === 'hr_round1') return { ownerRole: '面试官' as const, ownerName: record?.interviewer || 'HR面试官' };
  if (broad === 'business_review') return { ownerRole: '业务部门' as const, ownerName: '岗位所属业务负责人' };
  if (broad === 'business_round2') return { ownerRole: '面试官' as const, ownerName: record?.interviewer || '业务面试官' };
  if (broad === 'offer') return { ownerRole: 'HR' as const, ownerName: '招聘HR' };
  return { ownerRole: 'HR' as const, ownerName: '招聘HR' };
}

export interface StageResponsibility {
  ownerRole: ReminderOwnerRole;
  ownerName: string;
  todo: string;
  waitingFor?: string;
}

export function describeStageResponsibility(stageLabel: string, record?: InterviewRecord): StageResponsibility {
  const owner = stageOwner(stageLabel, record);
  const broad = broadStageFromLabel(stageLabel);
  if (broad === 'screening') return { ...owner, todo: '完成HR简历筛选并决定是否进入下一流程' };
  if (broad === 'ai_interview') {
    if (record?.status === 'candidate-confirming') return { ownerRole: '候选人', ownerName: record.candidateName, todo: '选择AI面试时间', waitingFor: 'HR/AI负责跟进候选人选时' };
    if (record?.status === 'scheduled' || record?.status === 'rescheduled') return { ...owner, todo: '按预约时间完成AI面试', waitingFor: '系统将在面试前自动提醒' };
    if (record?.status === 'feedback-pending') return { ownerRole: 'AI', ownerName: 'AI 招聘助手', todo: '生成AI面试评价并输出结果' };
    return { ...owner, todo: '发起AI面试邀约并跟进候选人选时' };
  }
  if (broad === 'hr_round1') {
    if (record?.status === 'candidate-confirming') return { ownerRole: '候选人', ownerName: record.candidateName, todo: '选择HR面试时间', waitingFor: 'HR负责跟进选时' };
    if (record?.status === 'scheduled' || record?.status === 'rescheduled') return { ...owner, todo: '按预约时间完成HR面试', waitingFor: '面试结束后提交评价' };
    if (record?.status === 'feedback-pending') return { ...owner, todo: '提交本轮面试评价与通过/不通过结论' };
    return { ...owner, todo: '安排HR面试' };
  }
  if (broad === 'business_review') return { ...owner, todo: '确认候选人简历是否通过', waitingFor: '通过后按岗位流程进入下一节点' };
  if (broad === 'business_round2') {
    if (record?.status === 'candidate-confirming') return { ownerRole: '候选人', ownerName: record.candidateName, todo: '选择业务部门面试时间', waitingFor: '业务部门/HR负责跟进选时' };
    if (record?.status === 'scheduled' || record?.status === 'rescheduled') return { ...owner, todo: '按预约时间完成业务部门面试', waitingFor: '面试结束后提交评价' };
    if (record?.status === 'feedback-pending') return { ...owner, todo: '提交业务面试评价与最终结论' };
    return { ...owner, todo: '安排业务部门面试' };
  }
  if (broad === 'offer') return { ...owner, todo: '核对并发送Offer，跟进候选人确认结果' };
  if (/待入职/.test(stageLabel)) return { ...owner, todo: '确认入职时间、资料与到岗状态' };
  if (/淘汰/.test(stageLabel)) return { ...owner, todo: '确认淘汰通知已完成并归档' };
  return { ...owner, todo: '确认当前流程状态' };
}

function priorityFor(date: Date, now: Date, category: ReminderCategory, title = ''): ReminderPriority {
  const overdueMinutes = Math.max(0, Math.floor((now.getTime() - date.getTime()) / 60_000));
  // 面试提醒按临近程度区分，避免“1天前”和“10分钟前”都被当成紧急。
  if (category === 'interview') {
    if (/时间已到|10分钟|5分钟/.test(title)) return 'urgent';
    if (/1小时|30分钟|60分钟/.test(title)) return 'high';
    return 'normal';
  }
  // 评价/业务判断属于阻塞型待办，先标重要，严重逾期后升级为紧急。
  if (category === 'feedback' || category === 'decision') return overdueMinutes >= 240 ? 'urgent' : 'high';
  if (category === 'offer') return overdueMinutes >= 480 ? 'urgent' : 'high';
  if (category === 'onboarding') return overdueMinutes >= 1440 ? 'high' : 'normal';
  return overdueMinutes >= 720 ? 'high' : 'normal';
}

function statusText(triggerAt: Date, now: Date) {
  const diff = triggerAt.getTime() - now.getTime();
  const abs = Math.abs(diff);
  const mins = Math.round(abs / 60_000);
  if (diff <= 0) {
    if (mins <= 2) return '刚刚到达提醒时间';
    if (mins < 60) return `已触发 ${mins} 分钟`;
    const hours = Math.round(mins / 60);
    return `已触发 ${hours} 小时`;
  }
  if (mins < 60) return `${mins} 分钟后提醒`;
  return `${Math.round(mins / 60)} 小时后提醒`;
}

function makeReminder(input: Omit<InterviewReminderItem, 'priority' | 'statusText'>, now: Date): InterviewReminderItem {
  const trigger = parseTime(input.triggerAt) || now;
  return { ...input, priority: priorityFor(trigger, now, input.category, input.title), statusText: statusText(trigger, now) };
}

export function buildInterviewReminders(params: {
  candidates: Candidate[];
  positions: JobPosition[];
  records: InterviewRecord[];
  events: InterviewEvent[];
  pipeline: Record<string, CandidatePipelineSnapshot>;
  config?: InterviewReminderRuleConfig;
  now?: Date;
}) {
  const { candidates, positions, records, events, pipeline } = params;
  const config = params.config || readInterviewReminderConfig();
  const now = params.now || new Date();
  if (!config.enabled) return [] as InterviewReminderItem[];
  const source: ReminderSource = 'workflow';
  const result: InterviewReminderItem[] = [];

  candidates.forEach(candidate => {
    if (candidate.status === 'rejected' || candidate.status === 'archived' || candidate.status === 'onboarded') return;
    const position = findCandidatePosition(candidate, positions);
    const stored = pipeline[candidate.id];
    const stageLabel = initialStageLabel(candidate, position, records, stored as any);
    const broad = broadStageFromLabel(stageLabel);
    const record = latestRecord(candidate.id, records);
    const responsibility = describeStageResponsibility(stageLabel, record);
    const stageStart = parseTime(stored?.updatedAt) || parseTime(candidate.updateTime) || now;

    if (broad === 'screening') {
      const triggerAt = plusHours(stageStart, config.hrScreeningHours);
      result.push(makeReminder({ id:`todo:${candidate.id}:screening`, category:'todo', title:'HR简历筛选待处理', candidateId:candidate.id, candidateName:candidate.name, positionTitle:position?.title || candidate.position, stageLabel, ownerRole:'HR', ownerName:'招聘HR', todo:responsibility.todo, remindTarget:'招聘HR', reason:`候选人仍停留在HR简历筛选节点超过 ${config.hrScreeningHours} 小时，需要明确通过或不通过。`, triggerAt:iso(triggerAt), dueAt:iso(triggerAt), source, route:'candidate', actionLabel:'查看简历筛选' }, now));
      return;
    }

    if (broad === 'business_review') {
      const triggerAt = plusHours(stageStart, config.businessReviewHours);
      result.push(makeReminder({ id:`decision:${candidate.id}:business-review`, category:'decision', title:'业务部门简历确认待办', candidateId:candidate.id, candidateName:candidate.name, positionTitle:position?.title || candidate.position, stageLabel, ownerRole:'业务部门', ownerName:'岗位所属业务负责人', todo:responsibility.todo, remindTarget:'岗位所属业务负责人 + 招聘HR', reason:`候选人已进入业务部门简历筛选节点，超过 ${config.businessReviewHours} 小时未完成时持续提醒。`, triggerAt:iso(triggerAt), dueAt:iso(triggerAt), source, route:'candidate', actionLabel:'查看业务确认' }, now));
      return;
    }

    if (broad === 'offer') {
      const triggerAt = plusHours(stageStart, config.offerHours);
      result.push(makeReminder({ id:`offer:${candidate.id}`, category:'offer', title:'Offer 待发送或确认', candidateId:candidate.id, candidateName:candidate.name, positionTitle:position?.title || candidate.position, stageLabel, ownerRole:'HR', ownerName:'招聘HR', todo:responsibility.todo, remindTarget:'招聘HR', reason:`候选人进入 Offer 节点后 ${config.offerHours} 小时内需要完成发送或确认状态。`, triggerAt:iso(triggerAt), dueAt:iso(triggerAt), source, route:'candidate', actionLabel:'发送 Offer 给候选人' }, now));
      return;
    }

    if (/待入职/.test(stageLabel)) {
      const triggerAt = plusHours(stageStart, config.onboardingHours);
      result.push(makeReminder({ id:`onboarding:${candidate.id}`, category:'onboarding', title:'待入职跟进', candidateId:candidate.id, candidateName:candidate.name, positionTitle:position?.title || candidate.position, stageLabel, ownerRole:'HR', ownerName:'招聘HR', todo:responsibility.todo, remindTarget:'招聘HR', reason:'候选人已经进入待入职阶段，需要确认到岗时间和入职资料。', triggerAt:iso(triggerAt), dueAt:iso(triggerAt), source, route:'candidate', actionLabel:'查看入职待办' }, now));
      return;
    }

    if (!record) return;
    const event = findEvent(record, events);

    if (record.status === 'candidate-confirming') {
      const base = parseTime(stored?.updatedAt) || parseTime(record.interviewTime) || stageStart;
      const triggerAt = plusHours(base, config.candidateConfirmHours);
      result.push(makeReminder({ id:`todo:${candidate.id}:${record.id}:confirm`, category:'todo', title:'候选人尚未选择面试时间', candidateId:candidate.id, candidateName:candidate.name, positionTitle:position?.title || candidate.position, stageLabel, ownerRole:broad==='business_round2'?'业务部门':'HR', ownerName:broad==='business_round2'?'业务部门 / HR':'招聘HR', todo:`提醒 ${candidate.name} 完成${broad==='ai_interview'?'AI':broad==='business_round2'?'业务部门':'HR'}面试选时`, remindTarget:`候选人 ${candidate.name}${broad==='business_round2'?' + 业务负责人':' + 招聘HR'}`, reason:`候选人收到选时链接后 ${config.candidateConfirmHours} 小时仍未确认。本次再次提醒沿用首次邀约时已设置的通知方式，不重新切换渠道。`, triggerAt:iso(triggerAt), dueAt:iso(triggerAt), source, route:'records', actionLabel:'提醒候选人' }, now));
    }

    if (record.status === 'scheduled' || record.status === 'rescheduled') {
      const interviewAt = event ? parseTime(`${event.date} ${event.startTime}`) : parseTime(record.interviewTime);
      if (interviewAt) {
        const reminderOffsets = broad === 'business_round2'
          ? Array.from(new Set([...config.interviewOffsetsMinutes, 5])).sort((a,b)=>b-a)
          : config.interviewOffsetsMinutes;
        reminderOffsets.forEach(offset => {
          const triggerAt = plusMinutes(interviewAt, -offset);
          const label = offset >= 1440 ? '1天' : offset >= 60 ? `${Math.round(offset/60)}小时` : `${offset}分钟`;
          const remindTarget = broad==='ai_interview' ? `候选人 ${candidate.name}` : `候选人 ${candidate.name} + 面试官 ${record.interviewer || responsibility.ownerName}`;
          const templatePreview = config.interviewReminderTemplate
            .replaceAll('{候选人}', candidate.name)
            .replaceAll('{岗位}', position?.title || candidate.position)
            .replaceAll('{面试轮次}', record.interviewRound || stageLabel)
            .replaceAll('{面试时间}', record.interviewTime || '待确认');
          result.push(makeReminder({ id:`interview:${candidate.id}:${record.id}:${offset}`, category:'interview', title:`面试${label}前提醒`, candidateId:candidate.id, candidateName:candidate.name, positionTitle:position?.title || candidate.position, stageLabel, ownerRole:responsibility.ownerRole, ownerName:responsibility.ownerName, todo:responsibility.todo, remindTarget, reason:`${record.interviewRound}将在 ${record.interviewTime} 开始。系统按设置在面试前 ${label} 提醒；通知内容使用HR维护的提醒模板：${templatePreview}`, triggerAt:iso(triggerAt), dueAt:iso(interviewAt), interviewTime:record.interviewTime, source, route:'calendar', actionLabel:broad==='ai_interview'?'查看AI面试':'进入/查看面试' }, now));
        });
        if (interviewAt.getTime() < now.getTime()) {
          result.push(makeReminder({ id:`interview:${candidate.id}:${record.id}:started`, category:'interview', title:'面试时间已到，请确认进展', candidateId:candidate.id, candidateName:candidate.name, positionTitle:position?.title || candidate.position, stageLabel, ownerRole:responsibility.ownerRole, ownerName:responsibility.ownerName, todo:'确认面试是否已开始；如已结束请及时进入评价环节', remindTarget:broad==='ai_interview'?`候选人 ${candidate.name}`:`候选人 ${candidate.name} + 面试官 ${record.interviewer || responsibility.ownerName}`, reason:`面试计划时间 ${record.interviewTime} 已经过，但当前记录仍为“待面试”。`, triggerAt:iso(interviewAt), dueAt:iso(interviewAt), interviewTime:record.interviewTime, source, route:'calendar', actionLabel:'查看面试日程' }, now));
        }
      }
    }

    if (record.status === 'feedback-pending') {
      const interviewAt = parseTime(record.interviewTime) || stageStart;
      const triggerAt = record.feedbackDueAt ? parseTime(record.feedbackDueAt) || plusHours(interviewAt, config.feedbackHours) : plusHours(interviewAt, config.feedbackHours);
      result.push(makeReminder({ id:`feedback:${candidate.id}:${record.id}`, category:'feedback', title:'面试评价待提交', candidateId:candidate.id, candidateName:candidate.name, positionTitle:position?.title || candidate.position, stageLabel, ownerRole:responsibility.ownerRole === 'AI' ? 'AI' : '面试官', ownerName:record.interviewer || responsibility.ownerName, todo:responsibility.todo, remindTarget:`${record.interviewer || responsibility.ownerName} + 招聘HR`, reason:'面试已经结束，当前流程等待评价结论后继续推进。', triggerAt:iso(triggerAt), dueAt:iso(triggerAt), interviewTime:record.interviewTime, source, route:'records', actionLabel:'提交评价' }, now));
    }
  });

  const unique = new Map<string, InterviewReminderItem>();
  result.forEach(item => unique.set(item.id, item));
  return Array.from(unique.values()).sort((a,b)=>new Date(a.triggerAt).getTime()-new Date(b.triggerAt).getTime());
}

export function filterActionableReminders(reminders: InterviewReminderItem[], now = new Date(), state = readInterviewReminderState()) {
  // 同一场面试可能配置“1天 / 1小时 / 10分钟 / 已到时间”多档提醒。
  // 到达更近的一档后，旧档位不再单独占据待办队列；如果最新一档被稍后提醒，也不会退回旧档位继续弹窗。
  const due = reminders.filter(item => new Date(item.triggerAt).getTime() <= now.getTime());
  const latestInterviewReminder = new Map<string, InterviewReminderItem>();
  const nonInterview: InterviewReminderItem[] = [];
  due.forEach(item => {
    if (item.category !== 'interview') { nonInterview.push(item); return; }
    const key = item.id.split(':').slice(0, -1).join(':');
    const current = latestInterviewReminder.get(key);
    if (!current || new Date(item.triggerAt).getTime() > new Date(current.triggerAt).getTime()) latestInterviewReminder.set(key, item);
  });
  return [...nonInterview, ...latestInterviewReminder.values()].filter(item => {
    const entry = state[item.id];
    // 待办是否真正完成由候选人流程状态决定；仅点击通知不能永久关闭尚未完成的流程任务。
    if (entry?.status === 'snoozed' && entry.snoozeUntil && new Date(entry.snoozeUntil).getTime() > now.getTime()) return false;
    return true;
  }).sort((a,b)=>{
    const weight:Record<ReminderPriority,number>={urgent:3,high:2,normal:1};
    return weight[b.priority]-weight[a.priority] || new Date(a.triggerAt).getTime()-new Date(b.triggerAt).getTime();
  });
}

export function reminderSummary(reminders: InterviewReminderItem[]) {
  return {
    total: reminders.length,
    urgent: reminders.filter(item=>item.priority==='urgent').length,
    interview: reminders.filter(item=>item.category==='interview').length,
    feedback: reminders.filter(item=>item.category==='feedback').length,
    todo: reminders.filter(item=>item.category!=='interview').length
  };
}
