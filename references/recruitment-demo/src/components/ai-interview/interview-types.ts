export type AiInterviewPage = 'calendar' | 'records';

export type CalendarViewMode = 'day' | 'week' | 'month';

export type InterviewEventType =
  | 'candidate-interview'
  | 'recruiting-meeting'
  | 'recruiting-task'
  | 'personal-reminder';

export type InterviewStatus =
  | 'scheduled'
  | 'candidate-confirming'
  | 'feedback-pending'
  | 'completed'
  | 'cancelled'
  | 'rescheduled'
  | 'change-requested';

export type InterviewResult = 'passed' | 'pending' | 'rejected' | 'none';
export type InterviewStageType = 'hr' | 'business' | 'ai';
export type InterviewAssignmentMode = 'hr-designated' | 'available-pool' | 'business-decides';
export type InterviewRound = '一面' | '二面' | '三面' | '四面' | '五面' | '六面' | '七面' | '八面' | '九面' | '十面';
export type AiReminderFrequency = 1 | 2 | 3 | 4 | 5;
export type NoticeChannel = 'sms' | 'email' | 'system';
export type CandidateDecisionChannel = 'email' | 'system';

export interface CalendarAttachment {
  id: string;
  name: string;
  size: number;
  type?: string;
}

export interface InterviewEvent {
  id: string;
  type: InterviewEventType;
  title: string;
  date: string;
  startTime: string;
  endTime: string;
  candidateId?: string;
  candidateName?: string;
  /** 多人面试保留 candidateId/candidateName 作为主候选人，以下字段保存完整参会名单。 */
  candidateIds?: string[];
  candidateNames?: string[];
  interviewFormat?: 'single' | 'group';
  candidateMeetingLinks?: Record<string, string>;
  positionId?: string;
  positionTitle?: string;
  interviewRound?: string;
  interviewStageType?: InterviewStageType;
  aiReminderFrequency?: AiReminderFrequency;
  aiPromptTemplateId?: string;
  aiPromptText?: string;
  interviewer?: string;
  interviewerIds?: string[];
  participantIds?: string[];
  location?: string;
  meetingMode?: 'online' | 'offline';
  offlineAddress?: string;
  meetingLink?: string;
  interviewerMeetingLink?: string;
  candidateBookingLink?: string;
  status?: InterviewStatus;
  source?: 'hr-created' | 'candidate-booked' | 'business-created' | 'system';
  note?: string;
  tag?: string;
  attachments?: CalendarAttachment[];
  candidateNoticeChannels?: NoticeChannel[];
  interviewerNoticeChannels?: NoticeChannel[];
  createdByCurrentHr?: boolean;
  conflictOverride?: boolean;
  coordinationNote?: string;
  assignedBy?: 'candidate-auto' | 'hr-manual' | 'business-manual' | 'workflow';
  /** HR 工作空间级隔离，同企业不同 HR 不共享岗位、候选人和面试数据。 */
  hrWorkspaceId?: string;
  /** 点击“简历通过并发送选时”的业务账号，决定候选人可见时间。 */
  bookingOwnerAccountId?: string;
  assignmentMode?: InterviewAssignmentMode;
  designatedInterviewerIds?: string[];
  /** 实际获得入场 token 的参会人，可与预约时间负责人不同。 */
  attendeeIds?: string[];
  /** AI 题目发布版本，会话创建时快照。 */
  promptVersion?: string;
  changeRequest?: {
    requestedDate: string;
    requestedStartTime: string;
    requestedEndTime: string;
    requestedAt: string;
  };
  cancelRequest?: {
    requestedAt: string;
    reason: string;
  };
}

export interface InterviewRecord {
  id: string;
  eventId?: string;
  candidateId: string;
  candidateName: string;
  source: string;
  positionTitle: string;
  interviewRound: string;
  interviewer: string;
  interviewerRole: string;
  interviewTime: string;
  durationMinutes: number;
  status: InterviewStatus;
  result: InterviewResult;
  aiSummaryStatus: 'generated' | 'pending';
  aiScore?: number;
  combinedScore?: number;
  combinedEvaluation?: string;
  feedbackDelayDays?: number;
  candidateInviteLink?: string;
  interviewerInviteLink?: string;
  interviewStageType?: InterviewStageType;
  meetingMode?: 'online' | 'offline';
  offlineAddress?: string;
  bookingMode?: 'candidate-select' | 'hr-schedule';
  interviewerAssignment?: 'auto-pool' | 'manual';
  feedbackRequired?: boolean;
  feedbackConfirmedAt?: string;
  feedbackDueAt?: string;
  feedbackReminderCount?: number;
  feedbackReminderLastAt?: string;
  feedbackExtensionCount?: number;
  feedbackExtensionHistory?: string[];
  interviewReminderSentAt?: string;
  interviewReminderType?: 'auto-5m';
  candidateNotificationStatus?: 'none' | 'pending' | 'sent';
  candidateNotificationChannels?: CandidateDecisionChannel[];
  candidateNotificationTemplate?: string;
  candidateNotifiedAt?: string;
  reportGeneratedAt?: string;
  flowSnapshotVersion?: string;
  promptVersion?: string;
}

export interface BookingRuleTimeRange {
  id: string;
  startTime: string;
  endTime: string;
}

export interface BookingRuleFormValue {
  id: string;
  positionId: string;
  positionTitle: string;
  department: string;
  interviewStage: string;
  interviewStageType: InterviewStageType;
  interviewerIds: string[];
  allowMultipleBooking: boolean;
  durationMinutes: number;
  meetingMode: string;
  candidateNotes: string;
  reminderText: string;
  repeatMode: 'weekly' | 'specific-date';
  weekdays: string[];
  specificDates: string[];
  timeRanges: BookingRuleTimeRange[];
  weeklySlots: string[];
  specificDateSlots: Record<string, string[]>;
  unavailableDates: string[];
  conflictReminder: boolean;
}

export interface ScheduleFormValue {
  scheduleType: 'candidate-interview' | 'personal-reminder';
  candidateId: string;
  candidateName: string;
  candidateIds: string[];
  candidateNames: string[];
  interviewFormat: 'single' | 'group';
  positionId: string;
  positionTitle: string;
  interviewRound: string;
  interviewStageType: InterviewStageType;
  interviewer: string;
  interviewerIds: string[];
  assignmentMode: InterviewAssignmentMode;
  participantIds: string[];
  date: string;
  startTime: string;
  endTime: string;
  timezone: string;
  meetingMode: 'online' | 'offline';
  meetingTool: string;
  location: string;
  autoMeetingLink: boolean;
  notifyCandidate: boolean;
  notifyInterviewer: boolean;
  candidateNoticeChannels: NoticeChannel[];
  interviewerNoticeChannels: NoticeChannel[];
  shareWithBusiness: boolean;
  aiReminderFrequency: AiReminderFrequency;
  aiPromptTemplateId: string;
  aiPromptText: string;
  internalNote: string;
  tag: string;
  attachments: CalendarAttachment[];
  /** 编辑已有面试时，默认只保存；HR可选择“保存并通知”再发送变更通知。 */
  notifyChanges?: boolean;
}

export interface OrganizationDepartment {
  id: string;
  name: string;
  parentId?: string;
  level: 1 | 2;
}

export interface OrganizationMemberPermissions {
  manageOrganization: boolean;
  manageJobs: boolean;
  manageTalent: boolean;
  manageInterview: boolean;
  manageSchedule: boolean;
  businessReview: boolean;
  sendOffer: boolean;
}

export interface OrganizationMember {
  id: string;
  name: string;
  email: string;
  phone?: string;
  title: string;
  departmentId: string;
  employmentStatus: 'active' | 'onboarding' | 'offboarding';
  canInterview: boolean;
  permissions?: OrganizationMemberPermissions;
}

export interface OrganizationSettings {
  departments: OrganizationDepartment[];
  members: OrganizationMember[];
  onboardingReminderDays: number;
  offboardingReminderDays: number;
}

export interface CandidateBooking {
  token: string;
  candidateId?: string;
  candidateName: string;
  positionId: string;
  positionTitle: string;
  eventId: string;
  date: string;
  startTime: string;
  endTime: string;
  status: 'confirmed' | 'cancelled' | 'change-requested';
}


export interface BusinessRecommendation {
  id: string;
  candidateId: string;
  candidateName: string;
  positionId?: string;
  positionTitle: string;
  businessUserName: string;
  businessUserId?: string;
  round: InterviewRound;
  resumeEvaluation: string;
  recommendationNote: string;
  status: 'pending-hr' | 'approved' | 'rejected' | 'candidate-booking' | 'scheduled';
  createdAt: string;
  candidateInviteLink?: string;
}

export interface InterviewEvaluation {
  eventId: string;
  candidateId: string;
  aiScore: number;
  aiEvaluation: string;
  aiStrengths: string[];
  aiRisks: string[];
  humanScore?: number;
  humanResult?: 'passed' | 'pending' | 'rejected';
  humanEvaluation?: string;
  combinedScore?: number;
  combinedEvaluation?: string;
  humanConfirmed?: boolean;
  humanConfirmedAt?: string;
  processScore?: number;
  processNotes?: string;
  aiReportGeneratedAt?: string;
  updatedAt: string;
}

export interface InterviewBadCase {
  id: string;
  eventId: string;
  candidateId: string;
  candidateName: string;
  positionTitle: string;
  interviewRound: string;
  interviewerRole: string;
  interviewerName: string;
  humanEvaluation: string;
  aiEvaluation: string;
  createdAt: string;
  syncedToResumePromptAt?: string;
  accountId?: string;
  accountName?: string;
  promptTarget?: 'resume-screening' | 'ai-interview';
  sourceKind?: 'hr-resume-reject' | 'business-resume-reject' | 'interview-reject';
  attentionPoints?: string[];
  missingSignals?: string[];
}

export interface InterviewFeedbackConfig {
  badCaseBatchSize: number;
}

export interface CandidateDecisionNotification {
  id: string;
  recordId: string;
  candidateId: string;
  candidateName: string;
  result: 'passed' | 'rejected';
  channels: CandidateDecisionChannel[];
  subject: string;
  content: string;
  sentAt: string;
}

export interface AiPromptTemplate {
  id: string;
  name: string;
  prompt: string;
  frequency: AiReminderFrequency;
  createdAt: string;
}
