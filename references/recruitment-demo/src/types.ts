/* 招聘演示副本，已适配虚构数据与本地运行。 */
/**
 * @license
 * SPDX-License-Identifier: Apache-2.0
 */

export interface Enterprise {
  id: string;
  tenantId?: string;
  name: string;
  logoColor: string; // Tailwind color class for Apple-like visual style
  industry: string;
  size: string; // e.g. "100-500人"
  activePositions: number;
  candidatesCount: number;
  unprocessedResumes: number;
  interviewRate: number; // percentage
}

export interface UserAccount {
  id: string;
  name: string;
  phone: string;
  email: string;
  associatedEnterpriseIds: string[];
  accountType?: 'HR' | 'BUSINESS' | 'CANDIDATE';
  tenantId?: string;
  /** 同企业 HR 共享组织架构，但招聘业务数据按该字段独立。 */
  hrWorkspaceId?: string;
  status?: 'pending' | 'active' | 'disabled';
}

export interface EducationItem {
  school: string;
  major: string;
  degree: string;
  period: string;
}

export interface WorkItem {
  company: string;
  position: string;
  period: string;
  desc: string;
  achievements?: string;
}

export interface ProjectItem {
  name: string;
  role: string;
  period: string;
  desc: string;
  tech?: string;
}

export interface CommLog {
  sender: string;
  content: string;
  time: string;
}

export interface ResumeVersion {
  version: string;
  date: string;
  source: string;
}

export interface Candidate {
  id: string;
  name: string;
  position: string; // Target / Applied position
  avatar: string;
  channel: 'Boss直聘' | '猎聘' | '智联招聘' | '员工内推' | '官网投递' | '世纪云猎' | '手动录入' | '批量导入' | '邮箱导入' | '供应商推荐';
  phone: string;
  email: string;
  status: 'resume_review' | 'interview' | 'offer' | 'onboarded' | 'rejected' | 'pending_review' | 'archived';
  matchScore: number; // 0 - 100 for AI candidate matching
  updateTime: string;
  skills: string[];
  education: string; // Brief education (e.g. "Peking University • Master")
  experience: string; // Brief experience description

  // Rich Structured Resume Fields
  lastCompany?: string;
  currentPosition?: string;
  gender?: string;
  age?: number;
  city?: string;
  workYears?: number;
  degree?: string;
  major?: string;

  educationHistory?: EducationItem[];
  workHistory?: WorkItem[];
  projectHistory?: ProjectItem[];

  // AI Analysis Results
  parseStatus?: 'pending' | 'parsing' | 'success' | 'failed';
  dedupStatus?: 'no_repeat' | 'suspected' | 'confirmed' | 'merged';
  similarityScore?: number;
  duplicatedWithId?: string;
  aiSummary?: string;
  aiHighlights?: string[];
  aiRisks?: string[];
  aiSkillsTags?: string[];
  aiIndustryTags?: string[];
  completeness?: number;
  suggestedQuestions?: string[];

  // Century Cloud Hunt Sync Metadata
  taskID?: string;
  syncTime?: string;
  greetingsStatus?: string; // e.g. "已回复"
  commRounds?: number;
  lastCommTime?: string;
  communications?: CommLog[];
  historyVersions?: ResumeVersion[];

  // HR & Interviewer evaluation fields with permissions & timestamps
  aiResumeScore?: number;
  aiInterviewScore?: number;
  interviewTime?: string;
  interviewEvaluationTime?: string;
  hrEvaluationText?: string;
  hrEvaluationResult?: string;
  hrEvaluationTime?: string;
  interviewerEvaluationText?: string;
  interviewerEvaluationResult?: string;
  interviewerEvaluationTime?: string;

  // HR review notes / metadata
  reviewerNotes?: string;
  customCandidatePrompt?: string;
  activityTimeline?: { title: string; operator: string; time: string; details?: string }[];
  duplicateRate?: number; // 0 - 100 for display
  riskLevel?: 'low' | 'medium' | 'high';
  aiEvaluation?: AiEvaluation;
  duplicateCheckResult?: DuplicateCheckResult;

  // New optional fields for advanced filtering and keyword indexing
  resumeText?: string;
  standardResumeText?: string;
  projectExperience?: string[];
  industryTags?: string[];
  talentTags?: string[];
  certificates?: string[];
  languageSkills?: string[];
  expectedCity?: string[];
  expectedSalaryMin?: number;
  expectedSalaryMax?: number;
  availability?: '立即到岗' | '1周内' | '2周内' | '1个月内' | '1个月以上' | '未知';
  jobSeekingStatus?: '在职，考虑机会' | '在职，积极求职' | '离职，正在求职' | '离职，可尽快到岗' | '暂不考虑机会' | '未知';
  lastActiveAt?: string;
  lastContactAt?: string;
  talentPoolStatus?: '活跃可推荐' | '待联系' | '已联系待反馈' | '已推荐岗位' | '暂不匹配' | '已归档' | '不再联系';
  hasInterviewHistory?: boolean;
  hasManagementExperience?: boolean;
  positionLevel?: string;
  talentPoolFolderId?: string;
  globalStatus?: '可联系' | '已入职' | '暂不考虑' | '黑名单' | '信息不完整' | '重复待合并';
  positionRelations?: Array<{
    positionId: string;
    positionTitle: string;
    department: string;
    location: string;
    aiScore: number;
    matchRate: number;
    stageStatus: string;
    owner: string;
    updatedTime: string;
  }>;
}

export interface AiEvaluation {
  totalScore: number;
  jobMatchScore: number;
  skillScore: number;
  experienceScore: number;
  industryScore: number;
  stabilityScore: number;
  potentialScore: number;
  riskDeduction: number;
  conclusion: '强烈推荐' | '推荐面试' | '待人工确认' | '不推荐';
  recommendationReasons: string[];
  riskWarnings: string[];
  suggestedQuestions: string[];
  evidenceSources: string[];
  generatedAt: string;
  modelVersion: string;
  hrAdopted?: boolean;
  hrAdjustmentNote?: string;
}

export interface DuplicateCheckResult {
  duplicateRate: number;
  status: '低重复' | '疑似重复' | '高重复' | '已合并' | '人工确认非重复';
  possibleDuplicateCandidateIds: string[];
  sources: string[];
  reasons: string[];
  phoneMatched: boolean;
  emailMatched: boolean;
  nameCompanyMatched: boolean;
  nameSchoolMajorMatched: boolean;
  workExperienceSimilarity: number;
  profileLinkMatched: boolean;
  mergeRecommendation: '建议合并' | '建议人工确认' | '无需合并';
  currentResumeVersion: string;
  historicalResumeVersions: string[];
}

export type HumanInterviewMeetingMode = 'online' | 'offline';
export type InterviewBookingMode = 'candidate-select' | 'hr-schedule';
export type InterviewerAssignmentMode = 'auto-pool' | 'manual';
export type InterviewNoticeChannel = 'sms' | 'email' | 'system';

export interface RecruitingStageConfig {
  stage: string;
  /** AI面试固定在线；HR/业务面试可按岗位节点配置线上或线下。 */
  meetingMode?: HumanInterviewMeetingMode;
  /** 线下面试必填；流程进入该节点时把地址发送给候选人和面试官。 */
  offlineAddress?: string;
  /** 候选人自主选时，或由HR/业务负责人直接排期。 */
  bookingMode?: InterviewBookingMode;
  /** 从部门可面试人员池自动分配空闲面试官，或由HR指定。 */
  interviewerAssignment?: InterviewerAssignmentMode;
  /** AI自动推进或创建面试后，默认通过哪些渠道通知候选人。 */
  candidateNoticeChannels?: InterviewNoticeChannel[];
  /** 人工面试创建/变更后，默认通过哪些渠道通知面试官。 */
  interviewerNoticeChannels?: InterviewNoticeChannel[];
}

export interface JobPosition {
  id: string;
  title: string;
  department: string;
  location: string;
  type: '全职' | '兼职' | '实习' | '远程';
  salary: string;
  status: '招募中' | '已暂停' | '已结束';
  applicantsCount: number;
  publishDate: string;
  promptTemplate?: string;
  /** 岗位级AI面试开关与提示词。招聘流程包含AI面试节点时生效。 */
  aiInterviewEnabled?: boolean;
  aiInterviewPrompt?: string;
  aiInterviewQuestionStyle?: 'balanced' | 'deep-dive' | 'structured';
  aiInterviewFollowupDepth?: number;
  headcount?: number; // 招聘人数
  pendingParseCount?: number; // 待解析
  pendingScreenCount?: number; // 待筛选
  aiRecommendedCount?: number; // AI推荐
  suspectedDuplicateCount?: number; // 疑似重复
  averageAiScore?: number; // 平均AI评分
  updateTime?: string; // 更新时间

  // upgraded JD + Talent portrait fields
  jdText?: string;
  requirements?: string[];
  highlights?: string[];
  talentPortrait?: {
    education?: string;
    skills?: string[];
    experience?: string;
    personality?: string;
  };
  screeningRules?: {
    hardConditions?: string[];
    softConditions?: string[];
    bonusPoints?: string[];
    dealbreakers?: string[];
    weights?: { [key: string]: number };
  };
  cloudHuntSynced?: boolean;
  recruitingStages?: string[];
  /** 与 recruitingStages 按索引对应；用于保存每个面试节点的线上/线下、选时及面试官分配规则。 */
  recruitingStageConfigs?: RecruitingStageConfig[];
  recruitingFlowTemplateId?: string;
  resumeTemplateId?: string;
  resumeTemplateName?: string;
}

export interface EmailLog {
  id: string;
  candidateName: string;
  candidateEmail: string;
  type: 'interview' | 'offer' | 'rejection';
  subject: string;
  content: string;
  sendTime: string;
  status: '成功' | '发送中';
}

export interface SyncRecord {
  id: string;
  syncTime: string;
  taskID: string;
  candidateID: string;
  candidateName: string;
  sourcePlatform: string;
  position: string;
  syncStatus: 'success' | 'failed' | 'syncing' | 'pending';
  parseStatus: 'success' | 'failed' | 'pending';
  dedupStatus: 'no_repeat' | 'suspected' | 'merged';
  onboardStatus: 'none' | 'filed';
  failReason?: string;
}

export interface HomeResumeRecord {
  id: string;
  candidateId: string;
  candidateName: string;
  source: '世纪云猎' | '手动录入' | '批量导入' | 'Boss直聘' | '猎聘' | '员工内推' | '官网投递' | '智联招聘';
  importMethod: '云猎同步' | '手动录入' | '批量导入';
  fileName: string;
  jobTitle: string;
  syncTime?: string;
  importTime: string;
  resumeUpdatedAt: string;
  parseStatus: '待解析' | '解析中' | '解析成功' | '解析失败';
  duplicateStatus: '低重复' | '疑似重复' | '高重复' | '待人工确认';
  duplicateRate?: number;
  aiScore?: number;
  matchScore?: number;
  aiConclusion?: '强烈推荐' | '推荐面试' | '待人工确认' | '不推荐';
  processStatus: string;
  failureReason?: string;
}

export interface TalentPoolAiEvaluation {
  candidateId: string;
  targetJobId?: string;
  targetJobTitle: string;
  temporaryJobDescription?: string;
  prompt: string;
  matchScore: number;
  aiScore: number;
  conclusion: '强烈推荐' | '推荐面试' | '待人工确认' | '不推荐';
  riskTags: string[];
  recommendationReasons: string[];
  riskWarnings: string[];
  suggestedQuestions: string[];
  generatedAt: string;
  modelVersion: string;
}
