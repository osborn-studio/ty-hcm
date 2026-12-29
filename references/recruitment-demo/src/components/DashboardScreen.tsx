/* 招聘演示副本，已适配虚构数据与本地运行。 */
/**
 * @license
 * SPDX-License-Identifier: Apache-2.0
 */

import React, { useEffect, useMemo, useState } from 'react';
import { motion, AnimatePresence } from 'motion/react';
import {
  Home,
  FileText,
  Briefcase,
  Users,
  Calendar,
  FolderOpen,
  Bell,
  Settings,
  LogOut,
  Sparkles,
  RefreshCw,
  Sliders,
  ShieldCheck,
  ToggleLeft,
  KeyRound,
  LayoutGrid,
  Check,
  CheckCircle,
  AlertTriangle,
  History,
  Info,
  Upload,
  X,
  Layers,
  Video,
  ChevronDown,
  ArrowLeft
} from 'lucide-react';
import { UserAccount, Enterprise, Candidate, JobPosition, SyncRecord, HomeResumeRecord } from '../types';
import DashboardHomeView from './DashboardHomeView';
import ResumeCenterView from './ResumeCenterView';
import ResumeDetailView from './ResumeDetailView';
import TalentPoolView from './TalentPoolView';
import AiInterviewView, { AiInterviewPage } from './AiInterviewView';
import CloudHuntSyncDrawer from './CloudHuntSyncDrawer';
import NotificationDrawer, { NotificationItem } from './NotificationDrawer';
import OrganizationSettingsPanel from './ai-interview/organization-settings-panel';
import AiPromptVersionPanel from './ai-interview/ai-prompt-version-panel';
import BadCaseSettingsPanel from './ai-interview/bad-case-settings-panel';
import InterviewProcessLogPanel from './ai-interview/interview-process-log-panel';
import InterviewReminderModal, { ReminderQuickAction } from './ai-interview/interview-reminder-modal';
import {
  InterviewReminderItem, buildInterviewReminders, filterActionableReminders, markReminderPopupShown,
  readInterviewReminderConfig, readInterviewReminderState, snoozeInterviewReminder,
  INTERVIEW_REMINDER_CHANGED_EVENT
} from './ai-interview/interview-reminder-engine';
import { EVENTS_STORAGE_KEY, INITIAL_INTERVIEW_EVENTS, INITIAL_INTERVIEW_RECORDS, RECORDS_STORAGE_KEY } from './ai-interview/interview-data';
import { appendInterviewProcessLog } from './ai-interview/interview-process-log';
import { INITIAL_SYNC_RECORDS, INITIAL_HOME_RESUME_RECORDS } from '../mockData';

function readDashboardStorage<T>(key: string, fallback: T): T {
  try { const raw = localStorage.getItem(key); return raw ? JSON.parse(raw) as T : fallback; }
  catch { return fallback; }
}

const PIPELINE_STORAGE_KEY = 's_ai_candidate_pipeline_v1';

interface DashboardScreenProps {
  user: UserAccount;
  activeCompany: Enterprise;
  allCompanies: Enterprise[];
  onCompanySwitch: (company: Enterprise) => void;
  onLogout: () => void;
  mockCandidates: Candidate[];
  mockPositions: JobPosition[];
  onSetCandidates: React.Dispatch<React.SetStateAction<Candidate[]>>;
  onSetPositions: React.Dispatch<React.SetStateAction<JobPosition[]>>;
  onAddPosition: (pos: JobPosition) => void;
  onUpdateCandidateStatus: (candidateId: string, newStatus: Candidate['status']) => void;
  onResetDemo: () => void;
}

export default function DashboardScreen({
  user,
  activeCompany,
  allCompanies,
  onCompanySwitch,
  onLogout,
  mockCandidates,
  mockPositions,
  onSetCandidates,
  onSetPositions,
  onAddPosition,
  onUpdateCandidateStatus,
  onResetDemo
}: DashboardScreenProps) {

  // Tab states: 'home' | 'resume_center' | 'talent_pool' | 'settings'
  const [currentTab, setCurrentTab] = useState<string>('home');
  const [aiInterviewPage, setAiInterviewPage] = useState<AiInterviewPage>('calendar');

  // Selected candidate for deep details view
  const [selectedCandidate, setSelectedCandidate] = useState<Candidate | null>(null);

  // Talent Pool filter states persisted across candidate views
  const [talentPoolKeywords, setTalentPoolKeywords] = useState<string[]>([]);
  const [talentPoolFilterState, setTalentPoolFilterState] = useState<any>(null);

  const handleDashboardDemoReset = () => {
    setTalentPoolFilterState(null);
    setTalentPoolKeywords([]);
    setSelectedCandidate(null);
    onResetDemo();
  };

  // Syncing simulation state
  const [isSyncingLoader, setIsSyncingLoader] = useState(false);

  // Upload overlays states
  const [showSingleUpload, setShowSingleUpload] = useState(false);
  const [showBulkUpload, setShowBulkUpload] = useState(false);

  // Bulk upload states
  const [bulkQueue, setBulkQueue] = useState<{ name: string; size: string; progress: number; status: 'waiting' | 'uploading' | 'parsing' | 'success' }[]>([]);
  const [isBulkProcessing, setIsBulkProcessing] = useState(false);
  const [bulkImportState, setBulkImportState] = useState<'idle' | 'importing' | 'completed'>('idle');
  const [isAiAnalysisEnabled, setIsAiAnalysisEnabled] = useState(true);

  // Resume center preloaded widget filters from homepage
  const [resumeFilter, setResumeFilter] = useState<{ type: string; value: string } | string | null>(null);

  // Sub-tabs in Settings panel
  const [subSettingsTab, setSubSettingsTab] = useState<string>('operation_logs');
  const [showPersonalSettingsModal, setShowPersonalSettingsModal] = useState<boolean>(false);

  // Sync Center and Notification panel states
  const [isSyncCenterOpen, setIsSyncCenterOpen] = useState(false);
  const [syncCenterInitialTab, setSyncCenterInitialTab] = useState<'all' | 'success' | 'parsing' | 'exceptions'>('all');
  const [isNotificationOpen, setIsNotificationOpen] = useState(false);
  const [openAiModalOnInit, setOpenAiModalOnInit] = useState(false);
  const [openDupDrawerOnInit, setOpenDupDrawerOnInit] = useState(false);
  const [openInterviewDetailOnInit, setOpenInterviewDetailOnInit] = useState(false);
  const [openInterviewRecordIdOnInit, setOpenInterviewRecordIdOnInit] = useState('');
  const [syncRecords, setSyncRecords] = useState<SyncRecord[]>(INITIAL_SYNC_RECORDS);
  const [homeResumeRecords, setHomeResumeRecords] = useState<HomeResumeRecord[]>(INITIAL_HOME_RESUME_RECORDS);
  const [syncDoneTrigger, setSyncDoneTrigger] = useState<number>(0);
  const [syncToastMessage, setSyncToastMessage] = useState<string | null>(null);
  const [activeAiEvaluationContext, setActiveAiEvaluationContext] = useState<any | null>(null);
  const [interviewReminders, setInterviewReminders] = useState<InterviewReminderItem[]>([]);
  const [activeInterviewReminder, setActiveInterviewReminder] = useState<InterviewReminderItem | null>(null);
  const [reminderPopupPausedUntil, setReminderPopupPausedUntil] = useState(0);
  const [notificationReadIds, setNotificationReadIds] = useState<Set<string>>(() => {
    try { return new Set(JSON.parse(localStorage.getItem('s_notification_read_ids_v2') || '[]') as string[]); }
    catch { return new Set<string>(); }
  });

  useEffect(() => {
    localStorage.setItem('s_notification_read_ids_v2', JSON.stringify(Array.from(notificationReadIds)));
  }, [notificationReadIds]);

  useEffect(() => {
    const refresh = () => {
      const records = readDashboardStorage(RECORDS_STORAGE_KEY, INITIAL_INTERVIEW_RECORDS);
      const events = readDashboardStorage(EVENTS_STORAGE_KEY, INITIAL_INTERVIEW_EVENTS);
      const pipeline = readDashboardStorage<Record<string, any>>(PIPELINE_STORAGE_KEY, {});
      const generated = buildInterviewReminders({ candidates: mockCandidates, positions: mockPositions, records, events, pipeline, config: readInterviewReminderConfig() });
      setInterviewReminders(filterActionableReminders(generated, new Date(), readInterviewReminderState()));
    };
    refresh();
    const timer = window.setInterval(refresh, 30_000);
    const events = ['s-ai-interview:records-changed','s-ai-interview:pipeline-changed','s-ai-interview:process-mode-changed',INTERVIEW_REMINDER_CHANGED_EVENT,'s-positions:changed'];
    events.forEach(name => window.addEventListener(name, refresh as EventListener));
    return () => { window.clearInterval(timer); events.forEach(name => window.removeEventListener(name, refresh as EventListener)); };
  }, [mockCandidates, mockPositions]);

  useEffect(() => {
    if (activeInterviewReminder || interviewReminders.length === 0 || Date.now() < reminderPopupPausedUntil) return;
    const config = readInterviewReminderConfig();
    if (!config.enabled || !config.popupEnabled) return;
    const stateStore = readInterviewReminderState();
    const repeatMs = Math.max(1, config.repeatHours) * 60 * 60 * 1000;
    const allowPriority = (priority: InterviewReminderItem['priority']) => config.autoPopupPriority === 'all' || (config.autoPopupPriority === 'high' ? priority === 'urgent' || priority === 'high' : priority === 'urgent');
    const first = interviewReminders.find(item => {
      if (!allowPriority(item.priority)) return false;
      const lastPopup = stateStore[item.id]?.lastPopupAt ? new Date(stateStore[item.id].lastPopupAt as string).getTime() : 0;
      return !lastPopup || Date.now() - lastPopup >= repeatMs;
    });
    if (!first) return;
    markReminderPopupShown(first.id);
    appendInterviewProcessLog({
      source: first.source === 'ai' ? 'ai' : 'workflow', status: 'info', action: '触发待办提醒',
      candidateId: first.candidateId, candidateName: first.candidateName, positionTitle: first.positionTitle,
      fromStage: first.stageLabel, toStage: first.stageLabel, reason: first.reason,
      detail: `推进负责人：${first.ownerName}；提醒对象：${first.remindTarget}；待办：${first.todo}；提醒：${first.title}`, actor: first.source === 'ai' ? 'AI 招聘助手' : '系统提醒'
    });
    setActiveInterviewReminder(first);
  }, [interviewReminders, activeInterviewReminder, reminderPopupPausedUntil]);

  const openInterviewReminder = (reminder: InterviewReminderItem) => {
    // 处理一条提醒后不连续弹下一条；其他待办继续保留在列表。
    setReminderPopupPausedUntil(Date.now() + 10 * 60 * 1000);
    // Reminder actions always return to the full interview-flow list first.
    // A reminder may focus/highlight one candidate, but it must not persist a single-candidate detail filter.
    setSelectedCandidate(null);
    setCurrentTab('ai_interview');
    setAiInterviewPage('records');
    setActiveInterviewReminder(null);
    window.setTimeout(() => window.dispatchEvent(new CustomEvent('s-ai-interview:focus-candidate', { detail: { candidateId: reminder.candidateId, candidateName: reminder.candidateName, stageLabel: reminder.stageLabel, route: 'records' } })), 80);
  };

  const handleReminderQuickAction = (reminder: InterviewReminderItem, action: ReminderQuickAction) => {
    setReminderPopupPausedUntil(Date.now() + 10 * 60 * 1000);
    if (action === 'locate') { openInterviewReminder(reminder); return; }
    if (action === 'open-candidate') {
      const candidate = mockCandidates.find(item => item.id === reminder.candidateId);
      setActiveInterviewReminder(null);
      if (candidate) {
        setCurrentTab('ai_interview');
        setAiInterviewPage('records');
        setSelectedCandidate(candidate);
      }
      return;
    }
    if (action === 'open-business') {
      setActiveInterviewReminder(null);
      window.open(`${window.location.origin}${window.location.pathname}#/business-interview`, '_blank', 'noopener,noreferrer');
      return;
    }
    setSelectedCandidate(null);
    setCurrentTab('ai_interview');
    setAiInterviewPage('records');
    setActiveInterviewReminder(null);
    window.setTimeout(() => {
      window.dispatchEvent(new CustomEvent('s-ai-interview:focus-candidate', { detail: { candidateId: reminder.candidateId, candidateName: reminder.candidateName, stageLabel: reminder.stageLabel, route: 'records' } }));
      window.dispatchEvent(new CustomEvent('s-ai-interview:reminder-quick-action', { detail: { candidateId: reminder.candidateId, action } }));
    }, 100);
    if (action === 'remind-candidate' || action === 'remind-evaluator') snoozeInterviewReminder(reminder.id, 30);
  };

  useEffect(() => {
    const showReminder = (event: Event) => {
      const detail = (event as CustomEvent<{ reminderId?: string }>).detail || {};
      const reminder = interviewReminders.find(item => item.id === detail.reminderId);
      if (reminder) setActiveInterviewReminder(reminder);
    };
    window.addEventListener('s-dashboard:show-interview-reminder', showReminder);
    return () => window.removeEventListener('s-dashboard:show-interview-reminder', showReminder);
  }, [interviewReminders]);

  const snoozeReminder = (reminder: InterviewReminderItem, minutes: number) => {
    snoozeInterviewReminder(reminder.id, minutes);
    appendInterviewProcessLog({source:'manual',status:'info',action:'稍后提醒',candidateId:reminder.candidateId,candidateName:reminder.candidateName,positionTitle:reminder.positionTitle,fromStage:reminder.stageLabel,toStage:reminder.stageLabel,reason:`HR将提醒延后 ${minutes} 分钟`,detail:reminder.title,actor:'HR'});
    setActiveInterviewReminder(null);
  };

  useEffect(() => {
    const handleAiInterviewNavigation = (event: Event) => {
      const detail = (event as CustomEvent<{ positionId?: string }>).detail || {};
      setSelectedCandidate(null);
      setCurrentTab('ai_interview');
      setAiInterviewPage('calendar');
      window.setTimeout(() => window.dispatchEvent(new CustomEvent('s-ai-interview:open-rule', { detail })), 0);
    };
    window.addEventListener('s-ai-interview:navigate', handleAiInterviewNavigation);
    return () => window.removeEventListener('s-ai-interview:navigate', handleAiInterviewNavigation);
  }, []);

  useEffect(() => {
    const openSettings = (event: Event) => {
      const detail = (event as CustomEvent<{ subTab?: string }>).detail || {};
      setSelectedCandidate(null);
      setCurrentTab('settings');
      if (detail.subTab) setSubSettingsTab(detail.subTab);
    };
    window.addEventListener('s-dashboard:open-settings', openSettings);
    return () => window.removeEventListener('s-dashboard:open-settings', openSettings);
  }, []);

  const [notifications, setNotifications] = useState<NotificationItem[]>([
    {
      id: 'notif_1',
      type: 'ai_score',
      title: 'AI 评分完成',
      description: '高级后端开发工程师候选人【样例02】的 AI 智筛评分与能力图谱已更新完成 (86分)。',
      time: '10分钟前',
      isRead: false,
      payload: { candidateId: 'cand_sample02' }
    },
    {
      id: 'notif_2',
      type: 'duplicate',
      title: '疑似重复档案警报',
      description: '检测到外部新拉取的【样例03】与已有候选人【样例01】重合率达 92%，面临翻单纠纷风险。',
      time: '30分钟前',
      isRead: false,
      payload: { candidateId: 'cand_sample03' }
    },
    {
      id: 'notif_3',
      type: 'parse_failed',
      title: '数据拉取及解析异常',
      description: '智联招聘同步过程中发现 1 份简历文件损坏（链接失效），AI 解析失败，请在简历中心人工排查。',
      time: '2小时前',
      isRead: false,
      payload: { route: 'resume_center', filter: { type: 'parseStatus', value: 'failed' } }
    },
    {
      id: 'notif_4',
      type: 'high_match',
      title: '高匹配候选人待推进',
      description: '候选人【样例04】岗位匹配度达 92%，具有极出色的分布式攻坚经验，系统建议直通面试。',
      time: '3小时前',
      isRead: false,
      payload: { route: 'resume_center', filter: { type: 'aiScore_80', value: '80' } }
    },
    {
      id: 'notif_5',
      type: 'sync_failed',
      title: '世纪云猎同步异常',
      description: '第三方企业账号 Boss直聘 登录态过期，自动刷新心跳受阻。点击查看并处理异常与重复详情。',
      time: '5小时前',
      isRead: false,
      payload: { route: 'sync_center', tab: 'exceptions', actionLabel: '处理同步异常', statusLabel: '同步失败', detailRows: [{ label: '同步源', value: 'Boss直聘' }, { label: '异常原因', value: '登录态已过期' }, { label: '建议处理', value: '重新授权后重试同步' }, { label: '影响范围', value: '本轮新增候选人未拉取' }] }
    },
    {
      id: 'notif_6',
      type: 'sync_success',
      title: '世纪云猎心跳同步成功',
      description: '今日自动同步成功，抓取并解析3位最新候选人。排重安全。',
      time: '8小时前',
      isRead: true,
      payload: { route: 'sync_center', tab: 'success', actionLabel: '查看同步明细', progress: 100, statusLabel: '同步成功', detailRows: [{ label: '同步源', value: '世纪云猎自动同步' }, { label: '新增候选人', value: '3 人' }, { label: '解析结果', value: '全部成功' }, { label: '排重结果', value: '无新增风险' }] }
    }
  ]);

  useEffect(() => {
    const addNotification = (event: Event) => {
      const detail = (event as CustomEvent<NotificationItem>).detail;
      if (!detail?.id) return;
      setNotificationReadIds(prev => { const next = new Set(prev); next.delete(detail.id); return next; });
      setNotifications(prev => [detail, ...prev.filter(item => item.id !== detail.id)]);
    };
    window.addEventListener('s-dashboard:add-notification', addNotification as EventListener);
    return () => window.removeEventListener('s-dashboard:add-notification', addNotification as EventListener);
  }, []);

  const reminderNotifications = useMemo<NotificationItem[]>(() => interviewReminders.map(reminder => ({
    id: `interview-reminder:${reminder.id}`,
    type: reminder.category === 'interview' ? 'interview_reminder' : 'workflow_todo',
    title: reminder.title,
    description: `${reminder.candidateName} · ${reminder.stageLabel} · 推进负责人：${reminder.ownerName} · 提醒对象：${reminder.remindTarget} · ${reminder.todo}`,
    time: reminder.statusText,
    isRead: notificationReadIds.has(`interview-reminder:${reminder.id}`),
    payload: { route: 'interview_reminder', reminderId: reminder.id, priority: reminder.priority, category: reminder.category, actionLabel: reminder.actionLabel || '查看面试待办' }
  })), [interviewReminders, notificationReadIds]);

  const bulkProgressNotification = useMemo<NotificationItem | null>(() => {
    if (bulkImportState === 'idle') return null;
    const total = Math.max(1, bulkQueue.length);
    const progress = bulkImportState === 'completed' ? 100 : Math.round(bulkQueue.reduce((sum, item) => sum + item.progress, 0) / total);
    const successCount = bulkQueue.filter(item => item.status === 'success').length;
    return {
      id: 'bulk-import-progress',
      type: 'bulk_import',
      title: bulkImportState === 'completed' ? '批量导入已完成' : '批量导入后台处理中',
      description: bulkImportState === 'completed' ? `本批次 ${bulkQueue.length} 份简历已完成解析与建档。` : `正在后台处理 ${bulkQueue.length} 份简历，可离开当前页面继续其他操作。`,
      time: bulkImportState === 'completed' ? '刚刚' : '进行中',
      isRead: notificationReadIds.has('bulk-import-progress'),
      payload: {
        route: 'bulk_import', progress, statusLabel: bulkImportState === 'completed' ? '全部完成' : `已完成 ${successCount}/${bulkQueue.length}`, actionLabel: '查看导入队列',
        detailRows: [
          { label: '任务类型', value: '批量简历导入' },
          { label: 'AI 分析', value: isAiAnalysisEnabled ? '已开启' : '未开启' },
          { label: '文件数量', value: `${bulkQueue.length} 份` },
          { label: '当前进度', value: `${progress}%` }
        ],
        items: bulkQueue.map(item => ({ name: item.name, status: item.status === 'success' ? '已完成' : item.status === 'parsing' ? 'AI解析中' : item.status === 'uploading' ? '上传中' : '等待中', progress: item.progress }))
      }
    };
  }, [bulkImportState, bulkQueue, notificationReadIds, isAiAnalysisEnabled]);

  const displayNotifications = useMemo(() => [
    ...reminderNotifications,
    ...(bulkProgressNotification ? [bulkProgressNotification] : []),
    ...notifications.map(item => ({ ...item, isRead: item.isRead || notificationReadIds.has(item.id) }))
  ], [reminderNotifications, bulkProgressNotification, notifications, notificationReadIds]);

  // Action: Mark single notification as read
  const handleMarkRead = (id: string) => {
    setNotificationReadIds(prev => new Set(prev).add(id));
    setNotifications(prev => prev.map(n => n.id === id ? { ...n, isRead: true } : n));
  };

  // Action: Mark all notifications as read
  const handleMarkAllRead = () => {
    setNotificationReadIds(prev => { const next = new Set(prev); displayNotifications.forEach(item => next.add(item.id)); return next; });
    setNotifications(prev => prev.map(n => ({ ...n, isRead: true })));
  };

  // Action: Link click routing from notification list
  const handleNotificationClick = (notif: NotificationItem) => {
    handleMarkRead(notif.id);
    if (notif.payload?.route === 'interview_reminder') {
      const reminder = interviewReminders.find(item => item.id === notif.payload.reminderId);
      setIsNotificationOpen(false);
      if (reminder) setActiveInterviewReminder(reminder);
      return;
    }
    if (notif.payload?.route === 'bulk_import') {
      setIsNotificationOpen(false);
      setCurrentTab('resume_center');
      setSelectedCandidate(null);
      setShowBulkUpload(true);
      return;
    }
    // 1. Mark as read
    setIsNotificationOpen(false);

    // Reset initialization flags
    setOpenAiModalOnInit(false);
    setOpenDupDrawerOnInit(false);

    // 2. Perform linking
    if (notif.payload?.candidateId) {
      const found = mockCandidates.find(c => c.id === notif.payload.candidateId);
      if (found) {
        if (notif.type === 'ai_score') {
          setOpenAiModalOnInit(true);
        } else if (notif.type === 'duplicate') {
          setOpenDupDrawerOnInit(true);
        }
        setSelectedCandidate(found);
      }
    } else if (notif.payload?.route === 'resume_center' && (notif.payload?.filter || notif.payload?.positionId)) {
      setCurrentTab('resume_center');
      setSelectedCandidate(null);
      setResumeFilter(notif.payload.positionId || notif.payload.filter);
    } else if (notif.payload?.route === 'sync_center') {
      setIsSyncCenterOpen(true);
      if (notif.payload?.tab) {
        setSyncCenterInitialTab(notif.payload.tab);
      }
    } else if (notif.payload?.route === 'settings') {
      setCurrentTab('settings');
      setSelectedCandidate(null);
      if (notif.payload?.subTab) {
        setSubSettingsTab(notif.payload.subTab);
      }
    }
  };

  // Handle navigate from home widgets to candidates/positions
  const handleNavigateWithFilter = (tabId: string, filter?: { type: string; value: string }) => {
    if (tabId === 'cloud_hunt_center') {
      setIsSyncCenterOpen(true);
      return;
    }
    setCurrentTab(tabId);
    setSelectedCandidate(null);
    if (tabId === 'resume_center' && filter) {
      setResumeFilter(filter);
    } else {
      setResumeFilter(null);
    }
  };

  // Action: Add new candidate helper
  const handleAddNewCandidate = (cand: Candidate) => {
    onSetCandidates(prev => {
      if (prev.some(c => c.id === cand.id)) return prev;
      return [cand, ...prev];
    });
  };

  // Start bulk import background processing
  const handleStartBulkProcess = (positionTitle: string) => {
    if (bulkQueue.length === 0) return;
    setIsBulkProcessing(true);
    setBulkImportState('importing');
    setNotificationReadIds(prev => { const next = new Set(prev); next.delete('bulk-import-progress'); return next; });
    setShowBulkUpload(false); // Close modal immediately so it runs in background!

    let currentIndex = 0;

    // First, set all to waiting
    setBulkQueue(prev => prev.map(item => ({ ...item, status: 'waiting' as const, progress: 0 })));

    const interval = setInterval(() => {
      setBulkQueue(prev => {
        // If we processed everything
        if (currentIndex >= prev.length) {
          clearInterval(interval);
          setIsBulkProcessing(false);
          setBulkImportState('completed');
          setNotificationReadIds(prevRead => { const next = new Set(prevRead); next.delete('bulk-import-progress'); return next; });

          // Add simulated candidates
          const rawCands = [
            { name: '样例06', school: '示例院校07 · 计算机博士', score: 95, company: '示例企业06技术研究院' },
            { name: '样例03', school: '示例院校06 · 信息管理硕士', score: 81, company: '示例企业08旅行网' },
            { name: '样例07', school: '示例院校03 · 软件工程本科', score: 76, company: '示例企业09金融' }
          ];

          rawCands.forEach((rc, index) => {
            const newCand: Candidate = {
              id: `cand_bulk_${Date.now()}_${index}`,
              name: rc.name,
              position: positionTitle || '高级 Java 后端开发工程师',
              avatar: rc.name[0],
              channel: '批量导入',
              phone: `1000020${1000 + index}`,
              email: `${rc.name}@example.invalid`,
              status: 'resume_review',
              matchScore: isAiAnalysisEnabled ? rc.score : undefined,
              updateTime: new Date().toLocaleDateString(),
              skills: ['Java', 'Golang', 'Spring Cloud', 'Redis', 'Kafka'],
              education: rc.school,
              experience: `${rc.name}在${rc.company}有相关研发核心经验。`,
              lastCompany: rc.company,
              gender: '男',
              age: 26 + index,
              city: '上海',
              workYears: 3 + index,
              degree: rc.school.includes('博士') ? '博士' : rc.school.includes('硕士') ? '硕士' : '本科',
              major: '软件工程',
              parseStatus: 'success',
              dedupStatus: index === 1 ? 'suspected' : 'no_repeat',
              completeness: 89,
              aiSummary: isAiAnalysisEnabled
                ? `通过高并发队列智能批量解析，其技术与背景匹配度评定为 ${rc.score} 分。`
                : '导入时未选择自动 AI 智能分析评估。您可以在列表或详情页中按需单独触发 AI 评价匹配。'
            };

            // Add directly
            onSetCandidates(prevCands => {
              if (prevCands.some(c => c.id === newCand.id)) return prevCands;
              return [newCand, ...prevCands];
            });
          });

          // Add a system notification about completion
          const newNotification: NotificationItem = {
            id: `notif_bulk_${Date.now()}`,
            type: 'bulk_import',
            title: '批量导入建档完成',
            description: `批量导入队列已完成并发高精度 AI 解析。3 份新简历已成功归档到【${positionTitle || '岗位'}】。`,
            time: '刚刚',
            isRead: false,
            payload: { route: 'bulk_import', progress: 100, statusLabel: '建档完成', actionLabel: '查看导入结果', detailRows: [
              { label: '处理数量', value: '3 份' }, { label: '成功建档', value: '3 份' }, { label: 'AI分析', value: isAiAnalysisEnabled ? '已完成' : '未启用' }, { label: '目标岗位', value: positionTitle || '岗位' }
            ] }
          };
          setNotifications(prevNotif => [newNotification, ...prevNotif]);

          return prev.map(item => ({ ...item, status: 'success' as const, progress: 100 }));
        }

        // Otherwise, update current and previous
        return prev.map((item, idx) => {
          if (idx === currentIndex) {
            return { ...item, status: 'parsing' as const, progress: 100 };
          }
          if (idx < currentIndex) {
            return { ...item, status: 'success' as const, progress: 100 };
          }
          return item;
        });
      });

      currentIndex++;
    }, 1000);
  };

  // Action: Modify candidate helper
  const handleUpdateCandidate = (updatedCand: Candidate) => {
    onSetCandidates(prev => {
      return prev.map(c => c.id === updatedCand.id ? updatedCand : c);
    });
    if (selectedCandidate && selectedCandidate.id === updatedCand.id) {
      setSelectedCandidate(updatedCand);
    }
  };

  // Action: Select candidate with active view overlays
  const handleSelectCandidateWithView = (cand: Candidate, view?: 'ai' | 'dup') => {
    setOpenAiModalOnInit(view === 'ai');
    setOpenDupDrawerOnInit(view === 'dup');
    setSelectedCandidate(cand);
  };

  // Action: Simulate cloud syncing with loaders
  const handleSyncCloudHuntApi = () => {
    if (isSyncingLoader) return;
    setIsSyncingLoader(true);
    const syncTaskId = `notif_sync_run_${Date.now()}`;
    setNotificationReadIds(prev => { const next = new Set(prev); next.delete(syncTaskId); return next; });
    setNotifications(prev => [{
      id: syncTaskId, type: 'sync_progress', title: '世纪云猎正在同步',
      description: '正在拉取候选人、解析简历并执行排重校验，完成后会在提醒中心更新结果。',
      time: '进行中', isRead: false,
      payload: { route: 'sync_center', tab: 'all', progress: 35, statusLabel: '拉取与解析中', actionLabel: '查看同步中心', detailRows: [
        { label: '同步来源', value: '世纪云猎' }, { label: '当前阶段', value: '拉取 → 解析 → 排重' }, { label: '任务状态', value: '后台运行' }, { label: '预计结果', value: '完成后自动提醒' }
      ] }
    }, ...prev]);

    window.setTimeout(() => {
      setNotifications(prev => prev.map(item => item.id === syncTaskId ? {
        ...item,
        description: '候选人拉取完成，正在执行 AI 解析、岗位归类与重复校验。',
        payload: { ...item.payload, progress: 68, statusLabel: 'AI解析与排重中', detailRows: [
          { label: '同步来源', value: '世纪云猎' }, { label: '当前阶段', value: 'AI解析 → 岗位归类 → 排重' }, { label: '任务状态', value: '后台运行' }, { label: '当前进度', value: '68%' }
        ] }
      } : item));
    }, 550);

    setTimeout(() => {
      // 1. Create the 3 new candidates
      const WangZihao: Candidate = {
        id: 'cand_synced_sample07',
        name: '样例08',
        position: '高级后端开发工程师 (Java/Go)',
        avatar: '样',
        channel: '世纪云猎',
        phone: '10000000001',
        email: 'person01@example.invalid',
        status: 'resume_review',
        matchScore: 84,
        updateTime: new Date().toLocaleDateString(),
        skills: ['Java', 'Spring Cloud', 'Redis', 'MySQL', 'Kafka', 'MyBatis'],
        education: '示例院校10 · 计算机科学与技术本科',
        experience: '4年高可用后端研发经验，熟练微服务高吞吐重构调优',
        lastCompany: '示例企业12',
        gender: '男',
        age: 27,
        city: '北京',
        workYears: 4,
        degree: '本科',
        major: '计算机科学与技术',
        parseStatus: 'success',
        dedupStatus: 'no_repeat',
        completeness: 86,
        aiSummary: '4年小米高可用中间件研发经历。代码结构严密、对分布式缓存高吞吐及负载雪崩治理经验充裕。',
        aiHighlights: ['熟手微服务底层重构与Kafka消息治理', '毕业于知名985学府'],
        aiRisks: ['期望薪酬接近预算上限']
      };

      const ZhangMeiling: Candidate = {
        id: 'cand_synced_sample08',
        name: '样例09',
        position: '高级产品经理 (千万级日活方向)',
        avatar: '样',
        channel: '世纪云猎',
        phone: '10000000002',
        email: 'person02@example.invalid',
        status: 'resume_review',
        matchScore: 88,
        updateTime: new Date().toLocaleDateString(),
        skills: ['Axure', 'PRD', '数据增长', '用户画像', 'A/B测试'],
        education: '示例院校08 · 工业设计硕士',
        experience: '5年大厂C端增长产品经验，主导过日活百万级产品矩阵',
        lastCompany: '示例企业03',
        gender: '女',
        age: 29,
        city: '北京',
        workYears: 5,
        degree: '硕士',
        major: '工业设计',
        parseStatus: 'success',
        dedupStatus: 'no_repeat',
        completeness: 90,
        aiSummary: '5年示例企业03高阶C端增长履历。极度重视A/B测试漏斗转换，能精打细算实现拉新变现双丰收。',
        aiHighlights: ['双一流名校硕士学历', '极强的数据感悟能力与产品Owner精神'],
        aiRisks: ['工作稳定性处于均值水平']
      };

      const LiuJianguo: Candidate = {
        id: 'cand_synced_sample09',
        name: '样例10',
        position: '前端架构专家',
        avatar: '样',
        channel: '世纪云猎',
        phone: '10000000003',
        email: 'person03@example.invalid',
        status: 'resume_review',
        matchScore: 81,
        updateTime: new Date().toLocaleDateString(),
        skills: ['React', 'TypeScript', '微前端', 'Vite', 'Webpack', 'Canvas'],
        education: '示例院校09 · 软件工程本科',
        experience: '6年研发实战背景，专注于微前端及大画板工程化底座搭建',
        lastCompany: '示例企业06',
        gender: '男',
        age: 31,
        city: '上海',
        workYears: 6,
        degree: '本科',
        major: '软件工程',
        parseStatus: 'success',
        dedupStatus: 'no_repeat',
        completeness: 85,
        aiSummary: '6年同济软件工程背景。熟悉大型前端架构重构，微前端底座与工程化工具链熟练。',
        aiHighlights: ['名校软件工程科班出身', '深耕前端高可用工具轮子沉淀'],
        aiRisks: ['抗压耐受力尚需线下复核']
      };

      // 2. Add candidates if not already exist
      onSetCandidates(prev => {
        const hasZihao = prev.some(c => c.id === WangZihao.id);
        const hasMeiling = prev.some(c => c.id === ZhangMeiling.id);
        const hasJianguo = prev.some(c => c.id === LiuJianguo.id);

        let next = [...prev];
        if (!hasJianguo) next = [LiuJianguo, ...next];
        if (!hasMeiling) next = [ZhangMeiling, ...next];
        if (!hasZihao) next = [WangZihao, ...next];
        return next;
      });

      // 3. Add home resume records
      const newHrr1: HomeResumeRecord = {
        id: 'hrr_synced_sample07_' + Date.now(),
        candidateId: 'cand_synced_sample07',
        candidateName: '样例08',
        source: 'Boss直聘',
        importMethod: '云猎同步',
        fileName: '样例08_后端开发_简历.pdf',
        jobTitle: '高级后端开发工程师 (Java/Go)',
        syncTime: new Date().toLocaleString(),
        importTime: new Date().toLocaleString(),
        resumeUpdatedAt: new Date().toLocaleDateString(),
        parseStatus: '解析成功',
        duplicateStatus: '低重复',
        duplicateRate: 11,
        aiScore: 84,
        matchScore: 84,
        aiConclusion: '强烈推荐',
        processStatus: '新候选人'
      };

      const newHrr2: HomeResumeRecord = {
        id: 'hrr_synced_sample08_' + Date.now(),
        candidateId: 'cand_synced_sample08',
        candidateName: '样例09',
        source: '猎聘',
        importMethod: '云猎同步',
        fileName: '样例09_产品经理_简历.pdf',
        jobTitle: '高级产品经理 (千万级日活方向)',
        syncTime: new Date().toLocaleString(),
        importTime: new Date().toLocaleString(),
        resumeUpdatedAt: new Date().toLocaleDateString(),
        parseStatus: '解析成功',
        duplicateStatus: '低重复',
        duplicateRate: 5,
        aiScore: 88,
        matchScore: 88,
        aiConclusion: '强烈推荐',
        processStatus: '新候选人'
      };

      const newHrr3: HomeResumeRecord = {
        id: 'hrr_synced_sample09_' + Date.now(),
        candidateId: 'cand_synced_sample09',
        candidateName: '样例10',
        source: 'Boss直聘',
        importMethod: '云猎同步',
        fileName: '样例10_前端架构_简历.pdf',
        jobTitle: '前端架构专家',
        syncTime: new Date().toLocaleString(),
        importTime: new Date().toLocaleString(),
        resumeUpdatedAt: new Date().toLocaleDateString(),
        parseStatus: '解析成功',
        duplicateStatus: '低重复',
        duplicateRate: 8,
        aiScore: 81,
        matchScore: 81,
        aiConclusion: '推荐面试',
        processStatus: '新候选人'
      };

      setHomeResumeRecords(prev => {
        return [newHrr1, newHrr2, newHrr3, ...prev];
      });

      // 4. Add sync records
      const newSync1: SyncRecord = {
        id: `sync_new_1_${Date.now()}`,
        syncTime: new Date().toLocaleString(),
        taskID: 'YH' + Date.now() + '_1',
        candidateID: 'cand_synced_sample07',
        candidateName: '样例08',
        sourcePlatform: 'Boss直聘',
        position: '高级后端开发工程师 (Java/Go)',
        syncStatus: 'success',
        parseStatus: 'success',
        dedupStatus: 'no_repeat',
        onboardStatus: 'none'
      };

      const newSync2: SyncRecord = {
        id: `sync_new_2_${Date.now()}`,
        syncTime: new Date().toLocaleString(),
        taskID: 'YH' + Date.now() + '_2',
        candidateID: 'cand_synced_sample08',
        candidateName: '样例09',
        sourcePlatform: '猎聘',
        position: '高级产品经理 (千万级日活方向)',
        syncStatus: 'success',
        parseStatus: 'success',
        dedupStatus: 'no_repeat',
        onboardStatus: 'none'
      };

      const newSync3: SyncRecord = {
        id: `sync_new_3_${Date.now()}`,
        syncTime: new Date().toLocaleString(),
        taskID: 'YH' + Date.now() + '_3',
        candidateID: 'cand_synced_sample09',
        candidateName: '样例10',
        sourcePlatform: 'Boss直聘',
        position: '前端架构专家',
        syncStatus: 'success',
        parseStatus: 'success',
        dedupStatus: 'no_repeat',
        onboardStatus: 'none'
      };

      setSyncRecords(prev => [newSync1, newSync2, newSync3, ...prev]);

      setIsSyncingLoader(false);
      setNotificationReadIds(prev => { const next = new Set(prev); next.delete(syncTaskId); return next; });
      setNotifications(prev => prev.map(item => item.id === syncTaskId ? {
        ...item, type: 'sync_success', title: '世纪云猎同步成功',
        description: '本次同步新增 3 份简历，解析与排重均已完成。', time: '刚刚', isRead: false,
        payload: { route: 'sync_center', tab: 'success', progress: 100, statusLabel: '同步完成', actionLabel: '查看同步明细', detailRows: [
          { label: '新增简历', value: '3 份' }, { label: '解析成功', value: '3/3' }, { label: '排重结果', value: '均为低重复' }, { label: '归档状态', value: '已进入岗位管理' }
        ] }
      } : item));
      setSyncToastMessage('世纪云猎同步完成，已新增 3 份简历。');
      setSyncDoneTrigger(prev => prev + 1);

      // Auto-hide toast after 5 seconds
      setTimeout(() => {
        setSyncToastMessage(null);
      }, 5000);
    }, 1500);
  };

  // Side navigation definition exactly mapping requested architecture
  const mainNavigationItems = [
    { id: 'home', label: '首页', icon: Home },
    { id: 'resume_center', label: '岗位管理', icon: FileText },
    { id: 'talent_pool', label: '企业人才库', icon: FolderOpen },
    {
      id: 'ai_interview',
      label: 'AI面试',
      icon: Video,
      children: [
        { id: 'calendar' as const, label: '面试日历', icon: Calendar },
        { id: 'records' as const, label: '面试流程', icon: FileText }
      ]
    }
  ];

  const unreadNotificationCount = displayNotifications.filter(item => !item.isRead).length;
  const currentPageLabel = selectedCandidate
    ? `候选人档案 · ${selectedCandidate.name}`
    : currentTab === 'home' ? '首页'
    : currentTab === 'resume_center' ? '岗位管理'
    : currentTab === 'talent_pool' ? '企业人才库'
    : currentTab === 'ai_interview' ? (aiInterviewPage === 'calendar' ? 'AI面试 · 面试日历' : 'AI面试 · 面试流程')
    : '系统设置';

  return (
    <div className="saas-app-shell min-h-screen bg-[#F4F6F8] flex text-gray-800 antialiased font-sans select-none">

      {/* 设置页保留窄图标栏，主导航内容收起，让设置工作区获得更大宽度 */}
      {currentTab === 'settings' && (
        <aside className="hidden h-screen w-16 shrink-0 flex-col items-center justify-between border-r border-gray-150 bg-white py-4 md:flex md:sticky md:top-0">
          <div className="flex flex-col items-center gap-3">
            <div className="flex h-9 w-9 items-center justify-center rounded-xl bg-blue-600 text-sm font-black text-white">S</div>
            <button onClick={()=>setCurrentTab('home')} title="返回主页面" aria-label="返回主页面" className="flex h-10 w-10 items-center justify-center rounded-xl text-gray-500 transition hover:bg-gray-100 hover:text-gray-900"><ArrowLeft className="h-5 w-5"/></button>
          </div>
          <div className="flex flex-col items-center gap-2">
            <span title="系统设置" className="flex h-10 w-10 items-center justify-center rounded-xl bg-blue-50 text-blue-600"><Settings className="h-5 w-5"/></span>
            <button onClick={onLogout} title="退出登录" className="flex h-10 w-10 items-center justify-center rounded-xl text-gray-400 transition hover:bg-rose-50 hover:text-rose-600"><LogOut className="h-5 w-5"/></button>
          </div>
        </aside>
      )}

      {/* LEFT APPLE-STYLE NAV SIDEBAR */}
      <aside className={currentTab === 'settings' ? 'hidden' : 'w-60 bg-white border-r border-gray-150 flex flex-col justify-between shrink-0 hidden md:flex h-screen sticky top-0'}>

        {/* TOP BRANDING & MAIN NAVIGATION LINKS */}
        <div className="p-5.5 space-y-6 flex-1 overflow-y-auto">
          {/* Logo Title Block */}
          <div className="flex items-center space-x-2.5">
            <div className="h-8.5 w-8.5 bg-blue-600 text-white rounded-xl flex items-center justify-center font-black tracking-tighter text-sm shadow-xs shrink-0 animate-pulse">
              S
            </div>
            <div>
              <h1 className="font-black text-sm text-gray-900 tracking-tight leading-none">世纪云猎</h1>
              <span className="text-[9.5px] text-gray-400 font-bold mt-1 inline-block uppercase tracking-wider">招聘管理系统</span>
            </div>
          </div>

          {/* Navigation Links Group */}
          <nav className="space-y-1">
            {mainNavigationItems.map((tab) => {
              const Icon = tab.icon;
              const isActive = currentTab === tab.id;
              const hasChildren = 'children' in tab && Array.isArray(tab.children);

              return (
                <div key={tab.id} className="space-y-1">
                  <button
                    type="button"
                    onClick={() => {
                      setCurrentTab(tab.id);
                      setSelectedCandidate(null);
                      setOpenInterviewDetailOnInit(false);
                    }}
                    className={`w-full flex items-center space-x-3 px-3.5 py-2.5 rounded-xl font-bold text-xs transition-all text-left cursor-pointer ${
                      isActive
                        ? 'bg-[#E6F4FF] text-[#1677FF] border border-[#BAE0FF]/35 shadow-3xs'
                        : 'text-gray-500 hover:text-black hover:bg-gray-100/60 border border-transparent'
                    }`}
                  >
                    <Icon className="h-4.5 w-4.5 shrink-0" />
                    <span className="flex-1">{tab.label}</span>
                    {hasChildren && (
                      <ChevronDown className={`h-3.5 w-3.5 transition-transform ${isActive ? 'rotate-180' : ''}`} />
                    )}
                  </button>

                  {hasChildren && isActive && (
                    <div className="ml-5 space-y-1 border-l border-blue-100 pl-3">
                      {tab.children.map((child) => {
                        const ChildIcon = child.icon;
                        const childActive = aiInterviewPage === child.id;
                        return (
                          <button
                            key={child.id}
                            type="button"
                            onClick={() => {
                              setCurrentTab('ai_interview');
                              setAiInterviewPage(child.id);
                              setSelectedCandidate(null);
                              setOpenInterviewDetailOnInit(false);
                            }}
                            className={`flex w-full items-center gap-2 rounded-lg px-3 py-2 text-left text-[10px] font-bold transition-colors ${
                              childActive
                                ? 'bg-blue-50 text-blue-600'
                                : 'text-gray-400 hover:bg-gray-50 hover:text-gray-700'
                            }`}
                          >
                            <ChildIcon className="h-3.5 w-3.5" />
                            {child.label}
                          </button>
                        );
                      })}
                    </div>
                  )}
                </div>
              );
            })}
          </nav>
        </div>

        {/* BOTTOM FIXED LINKS & SETTINGS AND USER CARD */}
        <div className="p-4.5 border-t border-gray-150 bg-gray-50/40 space-y-1">
          {/* User profile details */}
          <div
            onClick={() => setShowPersonalSettingsModal(true)}
            className="flex items-center space-x-2.5 px-3.5 py-2.5 hover:bg-gray-100 rounded-xl cursor-pointer transition-all border border-transparent hover:border-gray-200/50"
            title="点击打开个人账号设置"
          >
            <div className="h-7.5 w-7.5 rounded-full bg-blue-600 text-white flex items-center justify-center font-bold text-[11px] shrink-0">
              齐
            </div>
            <div className="truncate flex-1">
              <p className="font-bold text-xs text-gray-900 leading-none">演示成员01</p>
              <p className="text-[9.5px] text-gray-400 mt-1 flex items-center justify-between">
                <span>HR总监</span>
                <span className="text-[8px] bg-blue-50 text-blue-600 px-1 rounded border border-blue-100 font-bold">账号配置</span>
              </p>
            </div>
          </div>

          {/* Adjusted Settings position - Absolute bottom-left icon + text */}
          <button
            onClick={() => {
              setCurrentTab('settings');
              setSelectedCandidate(null);
            }}
            className={`w-full flex items-center space-x-3 px-3.5 py-2.5 rounded-xl font-bold text-xs transition-all text-left cursor-pointer ${
              currentTab === 'settings'
                ? 'bg-[#E6F4FF] text-[#1677FF] border border-[#BAE0FF]/35 shadow-3xs'
                : 'text-gray-500 hover:text-black hover:bg-gray-100/60 border border-transparent'
            }`}
          >
            <Settings className="h-4.5 w-4.5 shrink-0" />
            <span>设置</span>
          </button>

          <button
            onClick={onLogout}
            className="w-full flex items-center space-x-3 px-3.5 py-2.5 rounded-xl font-bold text-xs text-gray-500 hover:text-rose-600 hover:bg-rose-50/50 transition-all text-left cursor-pointer"
          >
            <LogOut className="h-4.5 w-4.5 shrink-0" />
            <span>退出登录</span>
          </button>
        </div>
      </aside>

      {/* MAIN WORKSPACE WRAPPER */}
      <main className="flex-1 flex flex-col min-w-0 overflow-y-auto">

        {/* TOP BAR - WITH GLOBAL RECRUITMENT TOOLBAR */}
        {!selectedCandidate && currentTab === 'home' && (
          <header className="bg-white border-b border-gray-150 px-6 py-4 flex items-center justify-between sticky top-0 z-30 shadow-xs select-none">
            <div className="flex items-center space-x-2">
              <span className="h-2.5 w-2.5 rounded-full bg-emerald-500 animate-pulse" />
              <p className="text-xs font-black text-gray-900 tracking-tight">
                世纪云猎招聘管理系统
              </p>
            </div>

            {/* Global top-right toolbar */}
            <div className="flex items-center space-x-3 text-xs font-bold">
              {/* 同步世纪云猎 Button */}
              <button
                onClick={handleSyncCloudHuntApi}
                disabled={isSyncingLoader}
                className="bg-blue-50 hover:bg-blue-100/80 text-blue-600 px-3 py-1.5 rounded-xl transition-all flex items-center space-x-1.5 cursor-pointer shadow-3xs disabled:opacity-50 disabled:cursor-not-allowed border border-blue-100"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${isSyncingLoader ? 'animate-spin' : ''}`} />
                <span>{isSyncingLoader ? '同步中...' : '同步世纪云猎'}</span>
              </button>

              {/* 批量导入简历 Button */}
              {bulkImportState === 'idle' && (
                <button
                  id="header-bulk-import-idle"
                  onClick={() => setShowBulkUpload(true)}
                  className="bg-blue-600 hover:bg-blue-700 text-white px-3 py-1.5 rounded-xl transition-all flex items-center space-x-1.5 cursor-pointer shadow-3xs"
                >
                  <Upload className="h-3.5 w-3.5" />
                  <span>批量导入简历</span>
                </button>
              )}
              {bulkImportState === 'importing' && (
                <button
                  id="header-bulk-import-importing"
                  onClick={() => setShowBulkUpload(true)}
                  className="bg-amber-500 hover:bg-amber-600 text-white px-3 py-1.5 rounded-xl transition-all flex items-center space-x-1.5 cursor-pointer shadow-3xs animate-pulse"
                >
                  <RefreshCw className="h-3.5 w-3.5 animate-spin" />
                  <span>正在导入...</span>
                </button>
              )}
              {bulkImportState === 'completed' && (
                <button
                  id="header-bulk-import-completed"
                  onClick={() => {
                    setBulkImportState('idle');
                    setBulkQueue([]);
                  }}
                  className="bg-emerald-600 hover:bg-emerald-700 text-white px-3 py-1.5 rounded-xl transition-all flex items-center space-x-1.5 cursor-pointer shadow-3xs"
                  title="导入完成，点击恢复正常批量导入"
                >
                  <CheckCircle className="h-3.5 w-3.5" />
                  <span>导入完成</span>
                </button>
              )}

              <span className="text-gray-200">|</span>

              {/* Notification Bell Button */}
              <button
                onClick={() => setIsNotificationOpen(true)}
                className="relative p-1.5 hover:bg-gray-100 rounded-xl text-gray-600 hover:text-black transition-all cursor-pointer"
                title={unreadNotificationCount ? `未读提醒 ${unreadNotificationCount} 条` : '查看提醒中心'}
              >
                <Bell className="h-4.5 w-4.5" />
                {unreadNotificationCount > 0 && (
                  <span className="absolute -right-1.5 -top-1.5 min-w-5 rounded-full bg-rose-500 px-1 text-center text-[10px] font-black leading-5 text-white ring-2 ring-white">{unreadNotificationCount > 99 ? '99+' : unreadNotificationCount}</span>
                )}
              </button>
            </div>
          </header>
        )}

        {(!(!selectedCandidate && currentTab === 'home')) && !(currentTab === 'ai_interview' && aiInterviewPage === 'records') && (
          <header className="sticky top-0 z-30 flex min-h-14 items-center justify-between border-b border-slate-200 bg-white/95 px-6 py-2.5 shadow-[0_1px_0_rgba(15,23,42,0.02)] backdrop-blur">
            <div>
              <p className="text-sm font-black text-slate-900">{currentPageLabel}</p>
              <p className="mt-0.5 text-[11px] font-medium text-slate-400">招聘工作台</p>
            </div>
            {!((currentTab === 'resume_center' || currentTab === 'talent_pool') && !selectedCandidate) && (
              <button
                type="button"
                onClick={() => setIsNotificationOpen(true)}
                className="relative p-1.5 hover:bg-gray-100 rounded-xl text-gray-600 hover:text-black transition-all cursor-pointer"
                title={unreadNotificationCount ? `未读提醒 ${unreadNotificationCount} 条` : '查看提醒中心'}
                aria-label="提醒"
              >
                <Bell className="h-4.5 w-4.5" />
                {unreadNotificationCount > 0 && (
                  <span className="absolute -right-1.5 -top-1.5 min-w-5 rounded-full bg-rose-500 px-1 text-center text-[10px] font-black leading-5 text-white ring-2 ring-white">{unreadNotificationCount > 99 ? '99+' : unreadNotificationCount}</span>
                )}
              </button>
            )}
          </header>
        )}

        {/* SUB-PANEL MAIN SCREEN AREA */}
        <div className="flex-1 p-6">
          <AnimatePresence mode="wait">
            {selectedCandidate ? (
              /* CANDIDATE DETAIL WORKSPACE */
              <motion.div
                key="detail_view"
                initial={{ opacity: 0, x: 20 }}
                animate={{ opacity: 1, x: 0 }}
                exit={{ opacity: 0, x: -20 }}
                className="h-full"
              >
                <ResumeDetailView
                  candidate={selectedCandidate}
                  allCandidates={mockCandidates}
                  allPositions={mockPositions}
                  searchKeywords={talentPoolKeywords}
                  recruitingStages={mockPositions.find(p => p.title === selectedCandidate.position || p.id === selectedCandidate.position)?.recruitingStages}
                  resumeTemplateId={mockPositions.find(p => p.title === selectedCandidate.position || p.id === selectedCandidate.position)?.resumeTemplateId}
                  onSelectCandidate={(cand) => {
                    setOpenAiModalOnInit(false);
                    setOpenDupDrawerOnInit(false);
                    setActiveAiEvaluationContext(null);
                    setOpenInterviewDetailOnInit(false);
                    setOpenInterviewRecordIdOnInit('');
                    setSelectedCandidate(cand);
                  }}
                  onClose={() => {
                    setOpenAiModalOnInit(false);
                    setOpenDupDrawerOnInit(false);
                    setActiveAiEvaluationContext(null);
                    setOpenInterviewDetailOnInit(false);
                    setOpenInterviewRecordIdOnInit('');
                    setSelectedCandidate(null);
                  }}
                  onUpdateCandidate={handleUpdateCandidate}
                  onGenerateProfile={(candId) => alert('档案已生成！已同步至企业人事系统。')}
                  currentRole="hr"
                  lang="zh"
                  initialOpenAiModal={openAiModalOnInit}
                  initialOpenDupDrawer={openDupDrawerOnInit}
                  initialOpenInterviewDetail={openInterviewDetailOnInit}
                  initialInterviewRecordId={openInterviewRecordIdOnInit}
                  customEvaluation={activeAiEvaluationContext}
                />
              </motion.div>
            ) : (
              /* TAB NAVIGATION WORKSPACE SCREEN ROUTING */
              <motion.div
                key={currentTab}
                initial={{ opacity: 0, y: 10 }}
                animate={{ opacity: 1, y: 0 }}
                exit={{ opacity: 0, y: -10 }}
                transition={{ duration: 0.15 }}
                className="space-y-6"
              >
                <>
                  {/* tab 1: Dashboard Home Workspace */}
                  {currentTab === 'home' && (
                    <DashboardHomeView
                      activeCompany={activeCompany}
                      candidates={mockCandidates}
                      positions={mockPositions}
                      homeResumeRecords={homeResumeRecords}
                      onSetHomeResumeRecords={setHomeResumeRecords}
                      syncDoneTrigger={syncDoneTrigger}
                      onSelectCandidateWithView={handleSelectCandidateWithView}
                      onSyncTrigger={handleSyncCloudHuntApi}
                      onBulkTrigger={() => setShowBulkUpload(true)}
                      isSyncingLoader={isSyncingLoader}
                    />
                  )}

                  {/* tab 2: Resume Center Search & Parsing */}
                  {currentTab === 'resume_center' && (
                    <ResumeCenterView
                      candidates={mockCandidates}
                      positions={mockPositions}
                      onAddCandidate={handleAddNewCandidate}
                      onSetCandidates={onSetCandidates}
                      onSelectCandidate={(cand) => setSelectedCandidate(cand)}
                      showSyncLoader={isSyncingLoader}
                      onTriggerSyncAnimation={handleSyncCloudHuntApi}
                      showSingleUpload={showSingleUpload}
                      onSetSingleUpload={setShowSingleUpload}
                      showBulkUpload={showBulkUpload}
                      onSetBulkUpload={setShowBulkUpload}
                      initialFilter={resumeFilter}
                      onClearFilter={() => setResumeFilter(null)}
                      onAddPosition={onAddPosition}
                      onUpdatePositions={onSetPositions}
                      bulkQueue={bulkQueue}
                      onSetBulkQueue={setBulkQueue}
                      isBulkProcessing={isBulkProcessing}
                      onSetIsBulkProcessing={setIsBulkProcessing}
                      bulkImportState={bulkImportState}
                      onSetBulkImportState={setBulkImportState}
                      isAiAnalysisEnabled={isAiAnalysisEnabled}
                      onSetIsAiAnalysisEnabled={setIsAiAnalysisEnabled}
                      onStartBulkProcess={handleStartBulkProcess}
                      onOpenNotifications={() => setIsNotificationOpen(true)}
                      unreadNotificationCount={unreadNotificationCount}
                    />
                  )}

                  {/* tab 6: Talent Pool Folder */}
                  {currentTab === 'talent_pool' && (
                    <TalentPoolView
                      candidates={mockCandidates}
                      positions={mockPositions}
                      onAddPosition={onAddPosition}
                      onSelectCandidate={(cand, context) => {
                        setOpenInterviewDetailOnInit(false);
                        setSelectedCandidate(cand);
                        if (context) {
                          if (context.view === 'ai') {
                            setOpenAiModalOnInit(true);
                          }
                          if (context.evaluation) {
                            setActiveAiEvaluationContext(context.evaluation);
                          }
                        }
                      }}
                      onUpdateCandidate={handleUpdateCandidate}
                      onSetCandidates={onSetCandidates}
                      savedFilterState={talentPoolFilterState}
                      onSaveFilterState={setTalentPoolFilterState}
                      onKeywordsChange={setTalentPoolKeywords}
                      onOpenNotifications={() => setIsNotificationOpen(true)}
                      unreadNotificationCount={unreadNotificationCount}
                    />
                  )}

                  {/* tab 7: AI Interview Workspace */}
                  {currentTab === 'ai_interview' && (
                    <AiInterviewView
                      candidates={mockCandidates}
                      positions={mockPositions}
                      activePage={aiInterviewPage}
                      onPageChange={setAiInterviewPage}
                      onUpdateCandidate={handleUpdateCandidate}
                      onResetDemo={handleDashboardDemoReset}
                      onOpenCandidateInterviewDetail={(candidateId, recordId) => {
                        const candidate = mockCandidates.find((item) => item.id === candidateId)
                          || mockCandidates.find((item) => item.status === 'interview')
                          || mockCandidates[0];

                        if (candidate) {
                          setOpenAiModalOnInit(false);
                          setOpenDupDrawerOnInit(false);
                          setOpenInterviewRecordIdOnInit(recordId || '');
                          setOpenInterviewDetailOnInit(Boolean(recordId));
                          setSelectedCandidate(candidate);
                        }
                      }}
                    />
                  )}

                  {/* tab 8: Settings Control Panel (Consolidating all 7 sub-items) */}
                  {currentTab === 'settings' && (
                    <div className="grid min-h-screen gap-4 lg:grid-cols-[230px_minmax(0,1fr)]">
                      <div className="h-fit rounded-2xl bg-white p-3 shadow-2xs lg:sticky lg:top-4">
                        <div className="mb-3 border-b border-gray-100 px-2 pb-3">
                          <div className="flex items-center justify-between gap-2"><div><p className="text-base font-black text-gray-950">系统设置</p><p className="mt-1 text-xs text-gray-400">选择左侧功能进行配置</p></div><button onClick={()=>setCurrentTab('home')} title="返回主页面" aria-label="返回主页面" className="flex h-9 w-9 items-center justify-center rounded-xl border border-gray-200 text-gray-600 hover:bg-gray-50"><ArrowLeft className="h-4 w-4"/></button></div>
                        </div>
                        <div className="flex flex-col gap-1 text-sm font-bold text-gray-500">
                          {[
                            { id: 'operation_logs', label: '数据操作日志' },
                            { id: 'interview_logs', label: '面试流程日志' },
                            { id: 'organization', label: '组织架构' },
                            { id: 'ai_interview_prompt', label: 'AI 面试题目' },
                            { id: 'bad_case', label: 'Bad Case 设置' },
                            { id: 'token_usage', label: 'Token 余额与消耗量' },
                            { id: 'system', label: '系统设置' },
                            { id: 'interface', label: '接口设置' },
                            { id: 'cloudhunt', label: '世纪云猎 API' },
                            { id: 'sync_records', label: '数据同步记录' },
                            { id: 'permissions', label: '权限设置' },
                            { id: 'fields', label: '字段配置' },
                            { id: 'ai_rules', label: 'AI 评分规则' },
                            { id: 'sync_rules', label: '数据同步规则' }
                          ].map((sub) => (
                            <button key={sub.id} onClick={() => setSubSettingsTab(sub.id)} className={`w-full rounded-xl px-3 py-2.5 text-left transition-all ${subSettingsTab === sub.id ? 'bg-blue-600 text-white shadow-sm' : 'text-gray-600 hover:bg-gray-50 hover:text-black'}`}>{sub.label}</button>
                          ))}
                        </div>
                      </div>

                      <div className="min-w-0 rounded-3xl bg-white p-5 shadow-2xs lg:p-7">
                      <div className="space-y-6 text-sm text-gray-600 font-medium leading-relaxed">

                        {subSettingsTab === 'organization' && (
                          <OrganizationSettingsPanel />
                        )}

                        {subSettingsTab === 'ai_interview_prompt' && (
                          <AiPromptVersionPanel positions={mockPositions} />
                        )}

                        {subSettingsTab === 'bad_case' && (
                          <BadCaseSettingsPanel />
                        )}

                        {subSettingsTab === 'interview_logs' && (
                          <InterviewProcessLogPanel />
                        )}

                        {/* Sub tab 0.1: Operation Logs */}
                        {subSettingsTab === 'operation_logs' && (
                          <div className="space-y-4">
                            <div className="border-b border-gray-100 pb-3 flex justify-between items-center">
                              <div>
                                <h3 className="font-bold text-sm text-gray-955">数据操作日志 (Audit Logs)</h3>
                                <p className="text-[10px] text-gray-400 mt-0.5">详细记录管理员、HR及AI智筛模型对候选人数据、岗位权限以及接口调用的每一次关键修改。</p>
                              </div>
                              <span className="text-[10px] bg-blue-50 text-blue-700 font-bold px-2.5 py-1 rounded-full border border-blue-100/50">
                                审计服务运行中
                              </span>
                            </div>

                            <div className="bg-white border border-gray-150 rounded-2xl overflow-hidden shadow-3xs">
                              <div className="overflow-x-auto">
                                <table className="w-full text-left text-[11px] border-collapse">
                                  <thead>
                                    <tr className="bg-gray-50 border-b border-gray-150 text-gray-400 font-bold select-none text-[9px] uppercase tracking-wider">
                                      <th className="p-3.5 pl-4">操作时间</th>
                                      <th className="p-3.5">操作人</th>
                                      <th className="p-3.5">操作类型</th>
                                      <th className="p-3.5">详情描述</th>
                                      <th className="p-3.5">IP/地址</th>
                                    </tr>
                                  </thead>
                                  <tbody className="divide-y divide-gray-100 font-medium text-gray-600">
                                    {[
                                      {
                                        time: '2026-06-29 11:34:02',
                                        operator: '演示成员01 (HR总监)',
                                        type: '批量导入岗位',
                                        detail: '将 3 位人才储备库候选人一键导入至「资深后端开发工程师」岗位',
                                        ip: '离线样例'
                                      },
                                      {
                                        time: '2026-06-29 10:15:30',
                                        operator: '演示成员01 (HR总监)',
                                        type: '修改简历流程',
                                        detail: '将候选人「样例02」流程状态推进至「专业初试评估」阶段',
                                        ip: '离线样例'
                                      },
                                      {
                                        time: '2026-06-29 09:00:15',
                                        operator: 'AI 智筛助手',
                                        type: 'AI 自动评分',
                                        detail: '完成对新回流候选人「样例03」的简历对齐与 RAG 精准打分 (88分)',
                                        ip: 'System Internal'
                                      },
                                      {
                                        time: '2026-06-28 17:45:00',
                                        operator: '演示成员01 (HR总监)',
                                        type: '优化页面配置',
                                        detail: '移除了职位管理和简历详情页面的“移入企业人才库”选项',
                                        ip: '离线样例'
                                      },
                                      {
                                        time: '2026-06-28 14:30:22',
                                        operator: '系统心跳任务',
                                        type: '心跳自动同步',
                                        detail: '完成今日第五次世纪云猎 Boss直聘 简历定时回流同步，排重安全',
                                        ip: 'System Internal'
                                      }
                                    ].map((log, idx) => (
                                      <tr key={idx} className="hover:bg-gray-50/50">
                                        <td className="p-3.5 pl-4 font-mono text-gray-400 text-[10px]">{log.time}</td>
                                        <td className="p-3.5 font-bold text-gray-900">{log.operator}</td>
                                        <td className="p-3.5">
                                          <span className="bg-blue-50 text-blue-700 px-2 py-0.5 rounded text-[9.5px] font-black border border-blue-100">
                                            {log.type}
                                          </span>
                                        </td>
                                        <td className="p-3.5 font-semibold text-gray-700">{log.detail}</td>
                                        <td className="p-3.5 font-mono text-gray-400 text-[10px]">{log.ip}</td>
                                      </tr>
                                    ))}
                                  </tbody>
                                </table>
                              </div>
                            </div>
                          </div>
                        )}

                        {/* Sub tab 0.2: Token Balance & Consumption */}
                        {subSettingsTab === 'token_usage' && (
                          <div className="space-y-5">
                            <div className="border-b border-gray-100 pb-3">
                              <h3 className="font-bold text-sm text-gray-955">Token 余额与消耗量分析</h3>
                              <p className="text-[10px] text-gray-400 mt-0.5">实时监控智能简历解析、RAG匹配度评估以及大模型交互产生的API Token消耗及预算指标。</p>
                            </div>

                            {/* Stats Display Grid */}
                            <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
                              <div className="bg-[#F7F9FC] border border-gray-150 p-4 rounded-2xl">
                                <p className="text-[10px] text-gray-400 font-bold uppercase tracking-wider">剩余 Token 余额</p>
                                <p className="text-xl font-black text-blue-650 mt-1">850,000 <span className="text-[10px] font-medium text-gray-400">Tokens</span></p>
                                <div className="mt-3 h-2 bg-gray-200 rounded-full overflow-hidden">
                                  <div className="h-full bg-blue-600 rounded-full" style={{ width: '85%' }} />
                                </div>
                                <p className="text-[9.5px] text-gray-400 mt-1.5 font-semibold">健康可用度: 85% (当前额度充足)</p>
                              </div>

                              <div className="bg-[#F7F9FC] border border-gray-150 p-4 rounded-2xl">
                                <p className="text-[10px] text-gray-400 font-bold uppercase tracking-wider">本月累计消耗</p>
                                <p className="text-xl font-black text-gray-900 mt-1">150,000 <span className="text-[10px] font-medium text-gray-400">Tokens</span></p>
                                <p className="text-[9.5px] text-emerald-600 mt-5 font-semibold flex items-center gap-1">
                                  <span>同比上月降低 12% (AI解析效率提升)</span>
                                </p>
                              </div>

                              <div className="bg-[#F7F9FC] border border-gray-150 p-4 rounded-2xl">
                                <p className="text-[10px] text-gray-400 font-bold uppercase tracking-wider">总历史累计消耗</p>
                                <p className="text-xl font-black text-gray-900 mt-1">1,250,000 <span className="text-[10px] font-medium text-gray-400">Tokens</span></p>
                                <button className="mt-3.5 bg-blue-600 hover:bg-blue-700 text-white font-bold text-[9px] px-3 py-1 rounded-lg cursor-pointer transition-all shadow-3xs">
                                  申请充值充额
                                </button>
                              </div>
                            </div>

                            {/* Breakdown of Usage */}
                            <div className="bg-white border border-gray-150 rounded-2xl p-4.5 space-y-3.5">
                              <h4 className="font-bold text-xs text-gray-900">AI 业务模块 Token 消耗占比 (消耗分解)</h4>

                              <div className="space-y-2.5">
                                {[
                                  { name: '智能简历对齐与 RAG 精准打分 (本地模拟评分)', percentage: '45%', count: '562,500 T', color: 'bg-blue-600' },
                                  { name: '高级多渠道简历结构化解析提取', percentage: '40%', count: '500,000 T', color: 'bg-indigo-600' },
                                  { name: '简历库深度多重排重与纠纷防范校验', percentage: '15%', count: '187,500 T', color: 'bg-gray-400' }
                                ].map((item, idx) => (
                                  <div key={idx} className="space-y-1">
                                    <div className="flex justify-between text-[10px] font-semibold text-gray-700">
                                      <span>{item.name}</span>
                                      <span className="font-black">{item.percentage} ({item.count})</span>
                                    </div>
                                    <div className="h-1.5 bg-gray-100 rounded-full overflow-hidden">
                                      <div className={`h-full ${item.color} rounded-full`} style={{ width: item.percentage }} />
                                    </div>
                                  </div>
                                ))}
                              </div>
                            </div>
                          </div>
                        )}

                        {/* Sub tab 1: System Settings */}
                        {subSettingsTab === 'system' && (
                          <div className="space-y-4">
                            <div className="border-b border-gray-100 pb-3">
                              <h3 className="font-bold text-sm text-gray-950">系统与全局运行环境</h3>
                              <p className="text-[10px] text-gray-400 mt-0.5">配置安全合规性、联系方式脱敏模式等基本环境开关。</p>
                            </div>
                            <div className="space-y-4">
                              <div className="flex justify-between items-center border-b border-gray-50 pb-3.5">
                                <div>
                                  <p className="font-bold text-gray-900">开启联系人脱敏掩码保护</p>
                                  <p className="text-[10.5px] text-gray-400 mt-0.5">高敏候选人联系电话及邮箱将进行中间四位遮罩加密，由系统虚拟中间号协助外呼沟通。</p>
                                </div>
                                <div className="h-5.5 w-10 bg-blue-600 rounded-full p-0.5 flex items-center justify-end cursor-pointer"><span className="h-4.5 w-4.5 bg-white rounded-full shadow-md animate-pulse" /></div>
                              </div>
                              <div className="flex justify-between items-center pb-3.5">
                                <div>
                                  <p className="font-bold text-gray-900">自动开启简历入库防翻单二次查重校验</p>
                                  <p className="text-[10.5px] text-gray-400 mt-0.5">当多渠道引入同一位候选人时，第一触点渠道将被自动锁定为归属。对相同手机、邮箱及同名同经历做99%硬碰撞阻断。</p>
                                </div>
                                <div className="h-5.5 w-10 bg-blue-600 rounded-full p-0.5 flex items-center justify-end cursor-pointer"><span className="h-4.5 w-4.5 bg-white rounded-full shadow-md animate-pulse" /></div>
                              </div>
                            </div>
                          </div>
                        )}

                        {/* Sub tab 2: Interface Settings */}
                        {subSettingsTab === 'interface' && (
                          <div className="space-y-4">
                            <div className="border-b border-gray-100 pb-3">
                              <h3 className="font-bold text-sm text-gray-950">外部 Webhook 与协同流转设置</h3>
                              <p className="text-[10px] text-gray-400 mt-0.5">配置外部招聘系统接入的 API Webhook 回调地址。</p>
                            </div>
                            <div className="space-y-3 font-bold text-gray-700">
                              <div className="space-y-1.5">
                                <label>回调 Webhook URL (企业专属推送终端)</label>
                                <input
                                  type="text"
                                  className="w-full border border-gray-200 rounded-lg p-2.5 font-mono text-xs font-semibold text-gray-800"
                                  value="离线演示，回调已停用"
                                  disabled
                                />
                              </div>
                              <div className="space-y-1.5">
                                <label>安全校验签名 (Signature Key)</label>
                                <input
                                  type="text"
                                  className="w-full border border-gray-200 rounded-lg p-2.5 font-mono text-xs font-semibold text-gray-800"
                                  value="离线演示，无签名"
                                  disabled
                                />
                              </div>
                            </div>
                          </div>
                        )}

                        {/* Sub tab 3: Century Cloud Hunt API Settings */}
                        {subSettingsTab === 'cloudhunt' && (
                          <div className="space-y-4">
                            <div className="border-b border-gray-100 pb-3">
                              <h3 className="font-bold text-sm text-gray-950">世纪云猎 API 集成网关</h3>
                              <p className="text-[10px] text-gray-400 mt-0.5">在这里认证并连通您在 Boss直聘、猎聘、智联等平台的第三方企业账号API。</p>
                            </div>
                            <div className="space-y-3 font-bold text-gray-700">
                              <div className="grid grid-cols-2 gap-4">
                                <div className="space-y-1.5">
                                  <label>云猎 Client ID</label>
                                  <input type="text" className="w-full border border-gray-200 rounded-lg p-2.5 font-mono" value="离线演示" disabled />
                                </div>
                                <div className="space-y-1.5">
                                  <label>云猎 Secret Key</label>
                                  <input type="password" className="w-full border border-gray-200 rounded-lg p-2.5 font-mono" value="••••••••••••••••••••••••" disabled />
                                </div>
                              </div>
                              <div className="p-3 bg-blue-50/50 border border-blue-100 rounded-xl flex items-center space-x-2.5 text-blue-700">
                                <ShieldCheck className="h-4.5 w-4.5 shrink-0" />
                                <span className="text-[10px] font-semibold">演示状态 · 仅使用本地样例，未连接第三方服务。</span>
                              </div>
                            </div>
                          </div>
                        )}

                        {/* Sub tab 4: Permissions */}
                        {subSettingsTab === 'permissions' && (
                          <div className="space-y-4">
                            <div className="border-b border-gray-100 pb-3">
                              <h3 className="font-bold text-sm text-gray-950">系统访问及协作角色权限分配</h3>
                              <p className="text-[10px] text-gray-400 mt-0.5">控制各业务团队在面试反馈、JD编写、评分修改等环节的安全屏障。</p>
                            </div>
                            <div className="space-y-3 font-medium text-gray-600">
                              <div className="p-3 border border-gray-150 rounded-xl flex justify-between items-center bg-gray-50/50">
                                <div>
                                  <p className="font-bold text-gray-900">允许“用人部门负责人”直接修改岗位提示词(Prompt)</p>
                                  <p className="text-[10px] text-gray-400 mt-0.5">开启后，部门经理可在岗位设置中微调模型打分细则词汇，下放智筛决策权。</p>
                                </div>
                                <div className="h-5.5 w-10 bg-blue-600 rounded-full p-0.5 flex items-center justify-end cursor-pointer"><span className="h-4.5 w-4.5 bg-white rounded-full shadow-sm" /></div>
                              </div>
                              <div className="p-3 border border-gray-150 rounded-xl flex justify-between items-center bg-gray-50/50">
                                <div>
                                  <p className="font-bold text-gray-900">对“外部猎头供应商”屏蔽联系电话一栏</p>
                                  <p className="text-[10px] text-gray-400 mt-0.5">安全合规，防止简历被第三方供应商离线抓取保存。</p>
                                </div>
                                <div className="h-5.5 w-10 bg-blue-600 rounded-full p-0.5 flex items-center justify-end cursor-pointer"><span className="h-4.5 w-4.5 bg-white rounded-full shadow-sm" /></div>
                              </div>
                            </div>
                          </div>
                        )}

                        {/* Sub tab 5: Fields Customization */}
                        {subSettingsTab === 'fields' && (
                          <div className="space-y-4">
                            <div className="border-b border-gray-100 pb-3">
                              <h3 className="font-bold text-sm text-gray-950">简历及招聘阶段表单字段管理</h3>
                              <p className="text-[10px] text-gray-400 mt-0.5">决定结构化解析时，优先沉淀与突出的数据行和列。</p>
                            </div>
                            <div className="flex flex-wrap gap-2 pt-1">
                              {['候选人基本资料', '核心前司背景', '求职最高学历', '技术栈列表', '近三年项目职责', '求职薪酬预算带', '期望工作地点', '离职倾向周期预测', '背调敏感标记'].map((fld, idx) => (
                                <span key={idx} className="bg-gray-50 border border-gray-200 text-gray-700 font-bold text-[10px] px-2.5 py-1 rounded">
                                  {fld}
                                </span>
                              ))}
                            </div>
                          </div>
                        )}
                        {subSettingsTab === 'sync_records' && (
                          <div className="space-y-4">
                            <div className="border-b border-gray-100 pb-3 flex justify-between items-center">
                              <div>
                                <h3 className="font-bold text-sm text-gray-950">数据同步记录与异常审计</h3>
                                <p className="text-[10px] text-gray-400 mt-0.5">查看从 Boss直聘、猎聘、智联等全渠道回流、解析及去重流转历史日志。</p>
                              </div>
                              <span className="text-[10px] bg-blue-50 text-blue-700 font-bold px-2.5 py-1 rounded-full border border-blue-100/50">
                                实时连通正常
                              </span>
                            </div>

                            <div className="bg-white border border-gray-150 rounded-xl overflow-hidden">
                              <div className="overflow-x-auto">
                                <table className="w-full text-left text-[11px] border-collapse">
                                  <thead>
                                    <tr className="bg-gray-50 border-b border-gray-100 text-gray-400 font-bold select-none text-[9px] uppercase tracking-wider">
                                      <th className="p-3 pl-4">同步时间</th>
                                      <th className="p-3">任务编号 / 候选人</th>
                                      <th className="p-3">平台来源</th>
                                      <th className="p-3">意向岗位</th>
                                      <th className="p-3 text-center">云猎拉取</th>
                                      <th className="p-3 text-center">AI解析</th>
                                      <th className="p-3 text-center">精准排重</th>
                                      <th className="p-3">错误/警告说明</th>
                                    </tr>
                                  </thead>
                                  <tbody className="divide-y divide-gray-100 font-medium text-gray-600">
                                    {[
                                      {
                                        id: 'sync_1',
                                        syncTime: '2026-06-25 10:28:30',
                                        taskID: 'SYNC-DEMO-01',
                                        candidateName: '样例01',
                                        sourcePlatform: 'Boss直聘',
                                        position: '高级产品经理 (千万级日活方向)',
                                        syncStatus: 'success',
                                        parseStatus: 'success',
                                        dedupStatus: 'no_repeat',
                                        failReason: '—'
                                      },
                                      {
                                        id: 'sync_2',
                                        syncTime: '2026-06-25 11:15:00',
                                        taskID: 'SYNC-DEMO-02',
                                        candidateName: '样例02',
                                        sourcePlatform: 'Boss直聘',
                                        position: '高级后端开发工程师 (Java/Go)',
                                        syncStatus: 'success',
                                        parseStatus: 'success',
                                        dedupStatus: 'no_repeat',
                                        failReason: '—'
                                      },
                                      {
                                        id: 'sync_3',
                                        syncTime: '2026-06-25 12:10:00',
                                        taskID: 'SYNC-DEMO-03',
                                        candidateName: '样例03',
                                        sourcePlatform: 'Boss直聘',
                                        position: '高级产品经理 (千万级日活方向)',
                                        syncStatus: 'success',
                                        parseStatus: 'success',
                                        dedupStatus: 'suspected',
                                        failReason: '疑似重复档案：样例01 (92%相似度)'
                                      }
                                    ].map((rec) => (
                                      <tr key={rec.id} className="hover:bg-gray-50/40">
                                        <td className="p-3 pl-4 font-mono text-gray-400 text-[10px]">{rec.syncTime}</td>
                                        <td className="p-3">
                                          <div className="font-bold text-gray-900">{rec.candidateName}</div>
                                          <div className="text-[9px] text-gray-400 font-mono">{rec.taskID}</div>
                                        </td>
                                        <td className="p-3">
                                          <span className="bg-gray-100 px-2 py-0.5 rounded text-[9.5px] font-bold text-gray-600">
                                            {rec.sourcePlatform}
                                          </span>
                                        </td>
                                        <td className="p-3 truncate max-w-[120px]" title={rec.position}>{rec.position}</td>
                                        <td className="p-3 text-center">
                                          <span className={`px-1.5 py-0.2 rounded font-bold text-[9px] ${
                                            rec.syncStatus === 'success' ? 'bg-emerald-50 text-emerald-700' : 'bg-rose-50 text-rose-700'
                                          }`}>
                                            {rec.syncStatus === 'success' ? '正常' : '异常'}
                                          </span>
                                        </td>
                                        <td className="p-3 text-center">
                                          <span className={`px-1.5 py-0.2 rounded font-bold text-[9px] ${
                                            rec.parseStatus === 'success' ? 'bg-emerald-50 text-emerald-700' : 'bg-amber-50 text-amber-700'
                                          }`}>
                                            {rec.parseStatus === 'success' ? '成功' : '排队中'}
                                          </span>
                                        </td>
                                        <td className="p-3 text-center">
                                          <span className={`px-1.5 py-0.2 rounded font-bold text-[9px] ${
                                            rec.dedupStatus === 'no_repeat' ? 'bg-gray-100 text-gray-600' : 'bg-rose-50 text-rose-700 animate-pulse'
                                          }`}>
                                            {rec.dedupStatus === 'no_repeat' ? '唯一' : '疑似重复'}
                                          </span>
                                        </td>
                                        <td className={`p-3 text-[10.5px] font-semibold ${rec.failReason !== '—' ? 'text-amber-600' : 'text-gray-400'}`}>
                                          {rec.failReason}
                                        </td>
                                      </tr>
                                    ))}
                                  </tbody>
                                </table>
                              </div>
                            </div>
                          </div>
                        )}

                        {subSettingsTab === 'ai_rules' && (
                          <div className="space-y-4">
                            <div className="border-b border-gray-100 pb-3">
                              <h3 className="font-bold text-sm text-gray-950">AI评分规则与权重比率设定</h3>
                              <p className="text-[10px] text-gray-400 mt-0.5">配置全站统一的 AI 智筛匹配度打分细则和核心履历权重比率。</p>
                            </div>
                            <div className="space-y-3 font-bold text-gray-700">
                              {[
                                { name: '技术栈匹配与底层攻坚经验权重', val: '35%' },
                                { name: '前沿项目实操与前司知名度权重', val: '25%' },
                                { name: '行业及业务成熟度重合权重', val: '20%' },
                                { name: '职业稳定系数与换轨周期权重', val: '20%' }
                              ].map((rule, idx) => (
                                <div key={idx} className="p-3 bg-gray-50 border border-gray-150 rounded-xl flex justify-between items-center">
                                  <span className="font-bold text-gray-700">{rule.name}</span>
                                  <span className="font-black text-blue-700 text-xs">{rule.val}</span>
                                </div>
                              ))}
                            </div>
                          </div>
                        )}

                        {/* Sub tab 7: Data Sync Rules */}
                        {subSettingsTab === 'sync_rules' && (
                          <div className="space-y-4">
                            <div className="border-b border-gray-100 pb-3">
                              <h3 className="font-bold text-sm text-gray-950">数据同步规则与心跳设定</h3>
                              <p className="text-[10px] text-gray-400 mt-0.5">配置全渠道自动心跳频率，使协同漏斗和同步完全静默执行。</p>
                            </div>
                            <div className="space-y-3 font-bold text-gray-700">
                              <div className="space-y-1.5">
                                <label>简历回流静默扫网频率</label>
                                <select className="w-full border border-gray-200 rounded-lg p-2 text-xs font-semibold text-gray-600">
                                  <option>每 10 分钟自动心跳拉取 (最速推荐同步)</option>
                                  <option>每 1 小时自动拉取</option>
                                  <option>每天定时 (凌晨 02:00 / 08:00) 统一归档回流</option>
                                </select>
                              </div>
                            </div>
                          </div>
                        )}

                      </div>
                      </div>
                    </div>
                  )}
                </>
              </motion.div>
            )}
          </AnimatePresence>
        </div>

      </main>

      {/* SYSTEM SLIDING OVERLAYS & DRAWS */}
      <CloudHuntSyncDrawer
        isOpen={isSyncCenterOpen}
        onClose={() => {
          setIsSyncCenterOpen(false);
          setSyncCenterInitialTab('all');
        }}
        syncRecords={syncRecords}
        candidates={mockCandidates}
        onAddCandidate={handleAddNewCandidate}
        onSetCandidates={onSetCandidates}
        initialTab={syncCenterInitialTab}
      />

      <NotificationDrawer
        isOpen={isNotificationOpen}
        onClose={() => setIsNotificationOpen(false)}
        notifications={displayNotifications}
        onMarkRead={handleMarkRead}
        onMarkAllRead={handleMarkAllRead}
        onNotificationClick={handleNotificationClick}
      />

      {activeInterviewReminder && (
        <InterviewReminderModal
          reminder={activeInterviewReminder}
          queueCount={interviewReminders.length}
          onClose={() => { const config=readInterviewReminderConfig(); setActiveInterviewReminder(null); setReminderPopupPausedUntil(Date.now() + Math.max(5,config.popupCooldownMinutes) * 60 * 1000); }}
          onHandle={openInterviewReminder}
          onSnooze={snoozeReminder}
          onQuickAction={handleReminderQuickAction}
        />
      )}

      {/* PERSONAL ACCOUNT SETTINGS MODAL */}
      {showPersonalSettingsModal && (
        <div className="fixed inset-0 bg-black/65 backdrop-blur-xs flex items-center justify-center z-50 p-4">
          <div className="bg-white rounded-3xl border border-gray-150 max-w-md w-full overflow-hidden shadow-2xl animate-scale-up text-xs text-gray-750">
            {/* Header */}
            <div className="px-6 py-4.5 border-b border-gray-100 flex justify-between items-center bg-gray-50/50">
              <h3 className="font-bold text-sm text-gray-955 tracking-tight flex items-center gap-1.5">
                <span className="h-6 w-6 rounded-full bg-blue-600 text-white flex items-center justify-center font-black text-xs">齐</span>
                <span>个人账号及所属企业设置</span>
              </h3>
              <button
                onClick={() => setShowPersonalSettingsModal(false)}
                className="p-1 hover:bg-gray-200 rounded-lg text-gray-400 hover:text-black cursor-pointer transition-all"
              >
                <X className="h-5 w-5" />
              </button>
            </div>

            <div className="p-6 space-y-4 max-h-[75vh] overflow-y-auto">

              {/* Profile Stats */}
              <div className="bg-blue-50/45 border border-blue-100 p-4 rounded-2xl flex items-center gap-3.5">
                <div className="h-10 w-10 bg-blue-600 text-white rounded-full flex items-center justify-center font-bold text-base shadow-inner shrink-0">
                  齐
                </div>
                <div>
                  <p className="font-bold text-sm text-blue-900">演示成员01</p>
                  <p className="text-[10px] text-blue-600 mt-0.5">世纪云猎高级企业管理员 | 系统超级管理端</p>
                </div>
              </div>

              {/* 1. Personal Information */}
              <div className="space-y-3">
                <h4 className="font-bold text-xs text-gray-900 border-l-2 border-blue-600 pl-1.5">1. 个人基本资料</h4>
                <div className="grid grid-cols-2 gap-3">
                  <div className="space-y-1">
                    <label className="font-bold text-gray-600 block">姓名</label>
                    <input
                      type="text"
                      defaultValue="演示成员01"
                      className="w-full px-3 py-2 bg-[#F7F9FC] border border-[#E5E7EB] rounded-xl font-bold text-[#1F2937] outline-none"
                    />
                  </div>
                  <div className="space-y-1">
                    <label className="font-bold text-gray-600 block">职位称号</label>
                    <input
                      type="text"
                      defaultValue="HR总监"
                      className="w-full px-3 py-2 bg-[#F7F9FC] border border-[#E5E7EB] rounded-xl font-bold text-[#1F2937] outline-none"
                    />
                  </div>
                </div>

                <div className="grid grid-cols-2 gap-3">
                  <div className="space-y-1">
                    <label className="font-bold text-gray-600 block">电子邮箱</label>
                    <input
                      type="email"
                      value="person04@example.invalid"
                      disabled
                      className="w-full px-3 py-2 bg-gray-50 border border-gray-150 rounded-xl text-gray-400 cursor-not-allowed"
                    />
                  </div>
                  <div className="space-y-1">
                    <label className="font-bold text-gray-600 block">绑定手机号</label>
                    <input
                      type="text"
                      value="100-****-0000"
                      disabled
                      className="w-full px-3 py-2 bg-gray-50 border border-gray-150 rounded-xl text-gray-400 cursor-not-allowed"
                    />
                  </div>
                </div>
              </div>

              {/* 2. Company Details */}
              <div className="space-y-3 pt-1">
                <h4 className="font-bold text-xs text-gray-900 border-l-2 border-blue-600 pl-1.5">2. 绑定公司信息</h4>
                <div className="space-y-3">
                  <div className="space-y-1">
                    <label className="font-bold text-gray-600 block">所属企业官方名称</label>
                    <input
                      type="text"
                      defaultValue="演示企业（总部）"
                      className="w-full px-3 py-2 bg-[#F7F9FC] border border-[#E5E7EB] rounded-xl font-bold text-[#1F2937] outline-none"
                    />
                  </div>

                  <div className="grid grid-cols-2 gap-3">
                    <div className="space-y-1">
                      <label className="font-bold text-gray-600 block">所处行业类别</label>
                      <input
                        type="text"
                        defaultValue="互联网/人力资源SAAS"
                        className="w-full px-3 py-2 bg-[#F7F9FC] border border-[#E5E7EB] rounded-xl font-semibold text-[#1F2937] outline-none"
                      />
                    </div>
                    <div className="space-y-1">
                      <label className="font-bold text-gray-600 block">企业雇员规模</label>
                      <select className="w-full px-3 py-2.5 bg-[#F7F9FC] border border-[#E5E7EB] rounded-xl font-semibold text-[#1F2937] outline-none cursor-pointer">
                        <option>100 - 499 人</option>
                        <option>500 - 1999 人</option>
                        <option>2000人以上</option>
                        <option>99人以下</option>
                      </select>
                    </div>
                  </div>
                </div>
              </div>

              {/* 3. Password Security Change */}
              <div className="space-y-3 pt-1">
                <h4 className="font-bold text-xs text-gray-900 border-l-2 border-blue-600 pl-1.5">3. 账号安全密码修改</h4>
                <div className="space-y-2.5">
                  <div className="space-y-1">
                    <label className="font-bold text-gray-600 block">当前登录密码</label>
                    <input
                      type="password"
                      placeholder="••••••••"
                      className="w-full px-3 py-2 bg-[#F7F9FC] border border-[#E5E7EB] rounded-xl text-[#1F2937] outline-none placeholder-gray-400"
                    />
                  </div>
                  <div className="grid grid-cols-2 gap-3">
                    <div className="space-y-1">
                      <label className="font-bold text-gray-600 block">输入新密码</label>
                      <input
                        type="password"
                        placeholder="新设定密码"
                        className="w-full px-3 py-2 bg-[#F7F9FC] border border-[#E5E7EB] rounded-xl text-[#1F2937] outline-none placeholder-gray-400"
                      />
                    </div>
                    <div className="space-y-1">
                      <label className="font-bold text-gray-600 block">确认新密码</label>
                      <input
                        type="password"
                        placeholder="再次输入以确认"
                        className="w-full px-3 py-2 bg-[#F7F9FC] border border-[#E5E7EB] rounded-xl text-[#1F2937] outline-none placeholder-gray-400"
                      />
                    </div>
                  </div>
                </div>
              </div>

              {/* Save & Confirm action buttons */}
              <div className="pt-4 border-t border-gray-100 flex justify-end space-x-2">
                <button
                  type="button"
                  onClick={() => setShowPersonalSettingsModal(false)}
                  className="px-4 py-2 bg-gray-100 hover:bg-gray-200 text-gray-700 font-bold rounded-xl cursor-pointer"
                >
                  取消
                </button>
                <button
                  type="button"
                  onClick={() => {
                    alert('个人及绑定公司信息、安全密码已成功保存并同步！');
                    setShowPersonalSettingsModal(false);
                  }}
                  className="px-4 py-2 bg-blue-600 hover:bg-blue-700 text-white font-bold rounded-xl cursor-pointer shadow-sm"
                >
                  确认保存修改
                </button>
              </div>

            </div>
          </div>
        </div>
      )}

    </div>
  );
}
