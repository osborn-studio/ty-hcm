/* 招聘演示副本，已适配虚构数据与本地运行。 */
import { BookingRuleFormValue, InterviewEvaluation, InterviewEvent, InterviewRecord } from './interview-types';

export const EVENTS_STORAGE_KEY = 's_ai_interview_events_v4';
export const RECORDS_STORAGE_KEY = 's_ai_interview_records_v4';
export const BOOKING_RULES_STORAGE_KEY = 's_ai_interview_booking_rules_v4';
export const BUSINESS_CANDIDATE_GRANTS_STORAGE_KEY = 's_ai_business_candidate_grants_v1';
export const BUSINESS_SHARE_AUDIT_STORAGE_KEY = 's_ai_business_share_audit_v1';
export const CANDIDATE_BOOKINGS_STORAGE_KEY = 's_ai_candidate_bookings_v1';
export const BUSINESS_RECOMMENDATIONS_STORAGE_KEY = 's_ai_business_recommendations_v1';
export const INTERVIEW_EVALUATIONS_STORAGE_KEY = 's_ai_interview_evaluations_v1';
export const AI_PROMPT_TEMPLATES_STORAGE_KEY = 's_ai_prompt_templates_v1';
export const INTERVIEW_BAD_CASES_STORAGE_KEY = 's_ai_interview_bad_cases_v1';
export const INTERVIEW_FEEDBACK_CONFIG_STORAGE_KEY = 's_ai_interview_feedback_config_v1';
export const CANDIDATE_DECISION_NOTIFICATIONS_STORAGE_KEY = 's_ai_candidate_decision_notifications_v1';
export const RESUME_SCREENING_BAD_CASE_PROMPT_STORAGE_KEY = 's_ai_resume_bad_case_prompt_v1';

export interface BusinessCandidateGrant {
  id: string;
  candidateId: string;
  positionId?: string;
  reviewerId: string;
  reviewerName: string;
  reviewerPhone: string;
  departmentId: string;
  departmentName: string;
  pushedBy: string;
  pushedAt: string;
}

/** 演示环境中由 HR 指定到具体业务人员的两条权限，用于直接验证部门与人员隔离。 */
export const INITIAL_BUSINESS_CANDIDATE_GRANTS: BusinessCandidateGrant[] = [
  { id:'grant-demo-sample01', candidateId:'cand_sample01', positionId:'pos_pm_senior', reviewerId:'org-product-guest', reviewerName:'演示成员02', reviewerPhone:'10000000008', departmentId:'dept-product-platform', departmentName:'平台产品部', pushedBy:'招聘 HR', pushedAt:'2026-08-25T09:00:00+08:00' },
  { id:'grant-demo-sample06', candidateId:'cand_demo_03', positionId:'pos_fe_expert', reviewerId:'org-tech-lead', reviewerName:'演示成员08', reviewerPhone:'10000000010', departmentId:'dept-tech', departmentName:'技术中心', pushedBy:'招聘 HR', pushedAt:'2026-08-25T09:10:00+08:00' }
];

export const CALENDAR_HOURS = [
  '08:00', '09:00', '10:00', '11:00', '12:00', '13:00',
  '14:00', '15:00', '16:00', '17:00', '18:00', '19:00'
] as const;

const BASE_INTERVIEW_EVENTS: InterviewEvent[] = [
  {
    id: 'interview-1',
    type: 'candidate-interview',
    title: '样例01 · 高级产品经理',
    date: '2026-08-11',
    startTime: '10:00',
    endTime: '10:45',
    candidateId: 'cand_sample01',
    candidateName: '样例01',
    positionId: 'pos_pm_senior',
    positionTitle: '高级产品经理（千万级日活方向）',
    interviewRound: '一面',
    interviewStageType: 'hr',
    interviewer: '演示成员05',
    interviewerIds: ['org-hr-sample11'],
    meetingLink: '#/candidate-interview?token=demo-sample01',
    status: 'scheduled',
    source: 'candidate-booked'
  },
  {
    id: 'interview-2',
    type: 'candidate-interview',
    title: '样例02 · 高级后端开发工程师',
    date: '2026-08-11',
    startTime: '15:00',
    endTime: '16:00',
    candidateId: 'cand_sample02',
    candidateName: '样例02',
    positionId: 'pos_java_senior',
    positionTitle: '高级后端开发工程师（Java/Go）',
    interviewRound: '二面',
    interviewStageType: 'business',
    interviewer: '演示成员08、样例01',
    interviewerIds: ['org-tech-lead', 'org-tech-member'],
    meetingLink: '#/candidate-interview?token=demo-sample02',
    status: 'scheduled',
    source: 'hr-created'
  },
  {
    id: 'meeting-1',
    type: 'recruiting-meeting',
    title: '产品中心招聘周会',
    date: '2026-08-12',
    startTime: '10:00',
    endTime: '11:00',
    interviewer: '演示成员05',
    interviewerIds: ['org-hr-sample11'],
    location: '线上会议 · 招聘协同会议室',
    status: 'scheduled',
    source: 'hr-created'
  },
  {
    id: 'personal-1',
    type: 'personal-reminder',
    title: '招聘项目复盘会议',
    date: '2026-08-11',
    startTime: '13:30',
    endTime: '15:30',
    interviewer: '演示成员05',
    interviewerIds: ['org-hr-sample11'],
    status: 'scheduled',
    source: 'hr-created',
    createdByCurrentHr: true,
    tag: '会议',
    note: '复盘本周候选人进展、业务面试官反馈与下一步安排。',
    attachments: [{ id: 'att-demo-1', name: '本周面试复盘.xlsx', size: 18642, type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' }]
  },
  {
    id: 'interview-3',
    type: 'candidate-interview',
    title: '样例03 · 高级产品经理',
    date: '2026-08-14',
    startTime: '14:00',
    endTime: '14:45',
    candidateId: 'cand_sample03',
    candidateName: '样例03',
    positionId: 'pos_pm_senior',
    positionTitle: '高级产品经理（千万级日活方向）',
    interviewRound: '一面',
    interviewStageType: 'hr',
    interviewer: '演示成员06',
    interviewerIds: ['org-hr-sample12'],
    meetingLink: '#/candidate-interview?token=demo-sample03',
    status: 'candidate-confirming',
    source: 'hr-created'
  }
];

const DEMO_INTERVIEW_EVENT_SEEDS = [
  ['cand_demo_01','样例15','pos_pm_senior','高级产品经理（千万级日活方向）','2026-08-25','14:00','14:45','ai','一面','AI 面试官','ai-interviewer'],
  ['cand_demo_02','样例16','pos_java_senior','高级后端开发工程师（Java/Go）','2026-08-10','11:00','11:45','hr','一面','演示成员06','org-hr-sample12'],
  ['cand_demo_03','样例17','pos_fe_expert','前端架构专家','2026-08-10','15:00','16:00','business','二面','演示成员08','org-tech-lead'],
  ['cand_demo_04','样例18','pos_pm_senior','高级产品经理（千万级日活方向）','2026-08-11','09:00','09:45','business','二面','样例02','org-product-sample02'],
  ['cand_demo_05','样例19','pos_java_senior','高级后端开发工程师（Java/Go）','2026-08-12','14:00','15:00','business','二面','样例01','org-tech-member'],
  ['cand_demo_06','样例20','pos_fe_expert','前端架构专家','2026-08-12','16:00','16:45','hr','一面','演示成员05','org-hr-sample11'],
  ['cand_demo_07','样例21','pos_pm_senior','高级产品经理（千万级日活方向）','2026-08-13','09:00','09:45','hr','一面','演示成员06','org-hr-sample12'],
  ['cand_demo_08','样例22','pos_java_senior','高级后端开发工程师（Java/Go）','2026-08-13','15:00','16:00','business','二面','演示成员08','org-tech-lead'],
  ['cand_demo_09','样例23','pos_fe_expert','前端架构专家','2026-08-14','10:00','10:45','hr','一面','演示成员05','org-hr-sample11'],
  ['cand_demo_10','样例24','pos_pm_senior','高级产品经理（千万级日活方向）','2026-08-14','16:00','17:00','business','二面','演示成员02','org-product-guest'],
] as const;

const DEMO_INTERVIEW_EVENTS: InterviewEvent[] = DEMO_INTERVIEW_EVENT_SEEDS.map((seed,index)=>({
  id:`demo-interview-${String(index+1).padStart(2,'0')}`,
  type:'candidate-interview',
  candidateId:seed[0], candidateName:seed[1], positionId:seed[2], positionTitle:seed[3],
  title:`${seed[1]} · ${seed[3].replace(/（.*$/, '')}`,
  date:seed[4], startTime:seed[5], endTime:seed[6], interviewStageType:seed[7], interviewRound:seed[8],
  interviewer:seed[9], interviewerIds:[seed[10]],
  meetingLink:`#/candidate-interview?token=demo-${seed[0]}`,
  interviewerMeetingLink:seed[7]==='business'?`#/business-interview?eventId=demo-interview-${String(index+1).padStart(2,'0')}&candidateId=${seed[0]}`:undefined,
  status:index===0 ? 'scheduled' : index % 4 === 0 ? 'candidate-confirming' : 'scheduled',
  source:index % 2 === 0 ? 'hr-created' : 'candidate-booked',
  assignedBy:index % 3 === 0 ? 'candidate-auto' : 'hr-manual'
}));

export const INITIAL_INTERVIEW_EVENTS: InterviewEvent[] = [...BASE_INTERVIEW_EVENTS, ...DEMO_INTERVIEW_EVENTS];


const BASE_INTERVIEW_RECORDS: InterviewRecord[] = [
  {
    id: 'record-1', eventId: 'history-sample01-r2', candidateId: 'cand_sample01', candidateName: '样例01', source: 'BOSS直聘',
    positionTitle: '高级产品经理（千万级日活方向）', interviewRound: '二面',
    interviewer: '样例02', interviewerRole: '业务面试官', interviewTime: '2026-08-13 14:00',
    durationMinutes: 45, status: 'completed', result: 'passed', aiSummaryStatus: 'generated', interviewStageType: 'business', feedbackRequired: false, feedbackConfirmedAt: '2026-08-13T15:02:00+08:00', reportGeneratedAt: '2026-08-13T14:50:00+08:00', candidateNotificationStatus: 'pending',
    candidateInviteLink: '#/candidate-interview?token=demo-record-sample01&candidateId=cand_sample01&positionId=pos_pm_senior&direct=1', interviewerInviteLink: '#/business-interview?candidateId=cand_sample01'
  },
  {
    id: 'record-2', eventId: 'history-sample02-r1', candidateId: 'cand_sample02', candidateName: '样例02', source: '世纪云猎',
    positionTitle: '高级后端开发工程师（Java/Go）', interviewRound: '一面',
    interviewer: '演示成员05', interviewerRole: 'HR', interviewTime: '2026-08-11 09:00',
    durationMinutes: 45, status: 'completed', result: 'passed', aiSummaryStatus: 'generated', interviewStageType: 'hr', feedbackRequired: false, feedbackConfirmedAt: '2026-08-11T10:08:00+08:00', reportGeneratedAt: '2026-08-11T10:02:00+08:00', candidateNotificationStatus: 'pending',
    candidateInviteLink: '#/candidate-interview?token=demo-sample02&candidateId=cand_sample02&positionId=pos_java_senior&direct=1', interviewerInviteLink: '#/business-interview?candidateId=cand_sample02'
  },
  {
    id: 'record-feedback-demo', eventId: 'history-sample03-r1', candidateId: 'cand_sample03', candidateName: '样例03', source: '世纪云猎',
    positionTitle: '高级产品经理（千万级日活方向）', interviewRound: '一面',
    interviewer: '演示成员06', interviewerRole: 'HR', interviewStageType: 'hr', interviewTime: '2026-08-10 16:00',
    durationMinutes: 45, status: 'feedback-pending', result: 'none', aiSummaryStatus: 'generated', aiScore: 81,
    feedbackRequired: true, feedbackDueAt: '2026-08-12T16:00:00+08:00', feedbackReminderCount: 0,
    reportGeneratedAt: '2026-08-10T16:48:00+08:00', candidateNotificationStatus: 'pending',
    candidateInviteLink: '#/candidate-interview?token=demo-sample03-r1&candidateId=cand_sample03&positionId=pos_pm_senior&direct=1'
  }
];

const DEMO_RECORD_STAGES = [
  ['cand_demo_01','样例15','高级产品经理（千万级日活方向）','AI面试官','AI面试官','ai','一面','scheduled','none',82],
  ['cand_demo_02','样例16','高级后端开发工程师（Java/Go）','演示成员05','HR','hr','一面','scheduled','none',86],
  ['cand_demo_03','样例17','前端架构专家','演示成员08','业务面试官','business','二面','completed','passed',91],
  ['cand_demo_04','样例18','高级产品经理（千万级日活方向）','样例02','业务面试官','business','二面','feedback-pending','none',88],
  ['cand_demo_05','样例19','高级后端开发工程师（Java/Go）','样例01','业务面试官','business','二面','completed','passed',90],
  ['cand_demo_06','样例20','前端架构专家','演示成员05','HR','hr','一面','completed','passed',79],
  ['cand_demo_07','样例21','高级产品经理（千万级日活方向）','演示成员06','HR','hr','一面','feedback-pending','none',84],
  ['cand_demo_08','样例22','高级后端开发工程师（Java/Go）','演示成员08','业务面试官','business','二面','scheduled','none',89],
  ['cand_demo_09','样例23','前端架构专家','演示成员05','HR','hr','一面','candidate-confirming','none',80],
  ['cand_demo_10','样例24','高级产品经理（千万级日活方向）','演示成员02','业务面试官','business','二面','scheduled','none',93],
  ['cand_demo_11','样例25','高级后端开发工程师（Java/Go）','AI面试官','AI面试官','ai','一面','completed','passed',87],
  ['cand_demo_12','样例26','前端架构专家','演示成员06','HR','hr','一面','completed','rejected',76],
] as const;

const DEMO_INTERVIEW_RECORDS: InterviewRecord[] = DEMO_RECORD_STAGES.map((seed,index)=>({
  id:`demo-record-${String(index+1).padStart(2,'0')}`,
  eventId:index<10?`demo-interview-${String(index+1).padStart(2,'0')}`:`demo-history-${String(index+1).padStart(2,'0')}`,
  candidateId:seed[0], candidateName:seed[1], source:index%2===0?'世纪云猎':'BOSS直聘', positionTitle:seed[2],
  interviewer:seed[3], interviewerRole:seed[4], interviewStageType:seed[5], interviewRound:seed[6],
  interviewTime:index===0?'2026-08-25 14:00':`2026-08-${String(10+(index%5)).padStart(2,'0')} ${['09:00','10:30','14:00','15:30'][index%4]}`,
  durationMinutes:seed[5]==='business'?60:45,
  status:seed[7], result:seed[8], aiSummaryStatus:['completed','feedback-pending'].includes(seed[7])?'generated':'pending', aiScore:seed[9],
  feedbackRequired:seed[7]==='feedback-pending',
  feedbackConfirmedAt:seed[7]==='completed'?`2026-08-${String(10+(index%5)).padStart(2,'0')}T17:00:00+08:00`:undefined,
  reportGeneratedAt:['completed','feedback-pending'].includes(seed[7])?`2026-08-${String(10+(index%5)).padStart(2,'0')}T16:50:00+08:00`:undefined,
  candidateNotificationStatus:'pending',
  candidateInviteLink:`#/candidate-interview?token=demo-${seed[0]}&candidateId=${seed[0]}&direct=1`,
  interviewerInviteLink:seed[5]==='business'?`#/business-interview?candidateId=${seed[0]}`:undefined
}));

export const INITIAL_INTERVIEW_RECORDS: InterviewRecord[] = [...BASE_INTERVIEW_RECORDS, ...DEMO_INTERVIEW_RECORDS];


const BASE_INTERVIEW_EVALUATIONS: InterviewEvaluation[] = [
  { eventId:'history-sample01-r2', candidateId:'cand_sample01', aiScore:84, aiEvaluation:'AI评价：岗位理解和结构化表达较好，项目量化证据完整；建议继续核验跨团队推进中的个人贡献。', aiStrengths:['岗位理解清晰','回答有量化结果'], aiRisks:['跨团队推进细节仍需复核'], humanScore:88, humanResult:'passed', humanEvaluation:'业务面试官评价：业务判断成熟，能够把用户问题转化为产品方案，建议通过二面。', combinedScore:87, combinedEvaluation:'本轮为二面业务面试。以业务面试官“通过”结论为最终结果，AI评价作为辅助证据。', updatedAt:'2026-08-11T16:10:00+08:00' },
  { eventId:'history-sample02-r1', candidateId:'cand_sample02', aiScore:86, aiEvaluation:'AI评价：技术基础扎实，回答能够说明方案权衡和性能结果，风险点集中在复杂故障复盘深度。', aiStrengths:['技术基础扎实','方案权衡清楚'], aiRisks:['故障复盘可进一步深挖'], humanScore:90, humanResult:'passed', humanEvaluation:'HR评价：沟通清晰、求职动机稳定、薪资与到岗周期匹配，建议通过一面进入业务面。', combinedScore:89, combinedEvaluation:'本轮为一面HR面试。以HR“通过”结论为最终结果，AI评价作为辅助证据。', updatedAt:'2026-08-11T10:05:00+08:00' },
  { eventId:'history-sample03-r1', candidateId:'cand_sample03', aiScore:81, aiEvaluation:'AI面试总结：候选人需求分析与沟通表达较稳定，但对复杂业务优先级冲突的处理证据不足，建议面试官确认最终通过/不通过。', aiStrengths:['表达结构清晰','具备基础产品分析能力'], aiRisks:['复杂优先级冲突案例不足'], combinedScore:81, combinedEvaluation:'当前仅有AI面试总结，等待本轮HR确认最终结果。', aiReportGeneratedAt:'2026-08-10T16:48:00+08:00', updatedAt:'2026-08-10T16:48:00+08:00' }
];

const DEMO_INTERVIEW_EVALUATIONS: InterviewEvaluation[] = DEMO_RECORD_STAGES
  .map((seed,index)=>({seed,index}))
  .filter(({seed})=>['completed','feedback-pending'].includes(seed[7]))
  .map(({seed,index})=>({
    eventId:index<10?`demo-interview-${String(index+1).padStart(2,'0')}`:`demo-history-${String(index+1).padStart(2,'0')}`,
    candidateId:seed[0], aiScore:seed[9],
    aiEvaluation:`AI参考：候选人在${seed[2]}相关能力上整体表现稳定，建议结合人工面试证据完成最终判断。`,
    aiStrengths:['表达结构清晰','经历与岗位存在有效匹配'], aiRisks:['仍需核验关键项目中的个人贡献'],
    humanScore:seed[7]==='completed'?Math.min(96,Number(seed[9])+2):undefined,
    humanResult:seed[7]==='completed'?(seed[8] as 'passed'|'rejected'):undefined,
    humanEvaluation:seed[7]==='completed'?`人工评价：已完成本轮决策，结论为${seed[8]==='passed'?'通过':'不通过'}；人工决策优先于AI建议。`:undefined,
    combinedScore:seed[9], combinedEvaluation:seed[7]==='completed'?'人工结论已确认，系统可按照岗位流程自动进入下一阶段。':'等待面试官提交最终评价后自动推进。',
    updatedAt:`2026-08-${String(10+(index%5)).padStart(2,'0')}T17:05:00+08:00`
  }));

export const INITIAL_INTERVIEW_EVALUATIONS: InterviewEvaluation[] = [...BASE_INTERVIEW_EVALUATIONS, ...DEMO_INTERVIEW_EVALUATIONS];


const BASE_RULE: Omit<BookingRuleFormValue, 'id' | 'positionId' | 'positionTitle' | 'department' | 'interviewStage' | 'interviewStageType' | 'interviewerIds'> = {
  allowMultipleBooking: false,
  durationMinutes: 45,
  meetingMode: '在线视频面试',
  candidateNotes: '请提前 5 分钟打开面试链接完成设备检测。如需改期，请提交申请等待 HR 同意；取消可直接操作。',
  reminderText: '面试前 1 天与前 30 分钟自动提醒候选人与面试官。',
  repeatMode: 'weekly',
  weekdays: ['周一', '周二', '周三', '周四', '周五'],
  specificDates: [],
  timeRanges: [
    { id: 'range-am', startTime: '09:00', endTime: '12:00' },
    { id: 'range-pm', startTime: '14:00', endTime: '18:00' }
  ],
  weeklySlots: ['周一|09:00','周一|10:00','周一|11:00','周一|14:00','周一|15:00','周一|16:00','周二|09:00','周二|10:00','周二|11:00','周二|14:00','周二|15:00','周二|16:00','周三|09:00','周三|10:00','周三|11:00','周三|14:00','周三|15:00','周三|16:00','周四|09:00','周四|10:00','周四|11:00','周四|14:00','周四|15:00','周四|16:00','周五|09:00','周五|10:00','周五|11:00','周五|14:00','周五|15:00','周五|16:00'],
  specificDateSlots: {},
  unavailableDates: ['2026-08-15'],
  conflictReminder: true
};

export const INITIAL_BOOKING_RULES: BookingRuleFormValue[] = [
  {
    ...BASE_RULE,
    id: 'rule-pm-hr',
    positionId: 'pos_pm_senior',
    positionTitle: '高级产品经理（千万级日活方向）',
    department: '产品中心',
    interviewStage: '一面 · HR面',
    interviewStageType: 'hr',
    interviewerIds: ['org-hr-sample11']
  },
  {
    ...BASE_RULE,
    id: 'rule-pm-business',
    positionId: 'pos_pm_senior',
    positionTitle: '高级产品经理（千万级日活方向）',
    department: '产品中心',
    interviewStage: '二面 · 业务面',
    interviewStageType: 'business',
    interviewerIds: ['org-product-sample02', 'org-product-guest'],
    durationMinutes: 60,
    weekdays: ['周二', '周四'],
    weeklySlots: ['周二|14:00','周二|15:00','周二|16:00','周二|17:00','周四|14:00','周四|15:00','周四|16:00','周四|17:00'],
    timeRanges: [{ id: 'range-business', startTime: '14:00', endTime: '18:00' }]
  },
  {
    ...BASE_RULE,
    id: 'rule-java-hr',
    positionId: 'pos_java_senior',
    positionTitle: '高级后端开发工程师（Java/Go）',
    department: '人力资源中心',
    interviewStage: '一面 · HR面',
    interviewStageType: 'hr',
    interviewerIds: ['org-hr-sample11', 'org-hr-sample12']
  },
  {
    ...BASE_RULE,
    id: 'rule-fe-hr',
    positionId: 'pos_fe_expert',
    positionTitle: '前端架构专家',
    department: '人力资源中心',
    interviewStage: '一面 · HR面',
    interviewStageType: 'hr',
    interviewerIds: ['org-hr-sample11', 'org-hr-sample12']
  },
  {
    ...BASE_RULE,
    id: 'rule-fe-business',
    positionId: 'pos_fe_expert',
    positionTitle: '前端架构专家',
    department: '技术中心',
    interviewStage: '二面 · 业务面',
    interviewStageType: 'business',
    interviewerIds: ['org-tech-lead', 'org-tech-member'],
    durationMinutes: 60,
    weekdays: ['周二', '周四'],
    weeklySlots: ['周二|10:00','周二|11:00','周二|14:00','周二|15:00','周四|10:00','周四|11:00','周四|14:00','周四|15:00'],
    timeRanges: [{ id: 'range-fe-business', startTime: '10:00', endTime: '16:00' }]
  },
  {
    ...BASE_RULE,
    id: 'rule-java-business',
    positionId: 'pos_java_senior',
    positionTitle: '高级后端开发工程师（Java/Go）',
    department: '技术中心',
    interviewStage: '二面 · 业务面',
    interviewStageType: 'business',
    interviewerIds: ['org-tech-lead', 'org-tech-member'],
    durationMinutes: 60,
    weekdays: ['周一', '周三', '周五'],
    weeklySlots: ['周一|13:00','周一|14:00','周一|15:00','周一|16:00','周三|13:00','周三|14:00','周三|15:00','周三|16:00','周五|13:00','周五|14:00','周五|15:00','周五|16:00'],
    timeRanges: [{ id: 'range-java-business', startTime: '13:00', endTime: '17:00' }]
  }
];
