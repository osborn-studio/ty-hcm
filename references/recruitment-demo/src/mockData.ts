/* 招聘演示副本，已适配虚构数据与本地运行。 */
import { Enterprise, UserAccount, Candidate, JobPosition, SyncRecord, HomeResumeRecord } from './types';

export const INITIAL_COMPANIES: Enterprise[] = [
  {
    id: 'comp_demo_hq',
    name: '演示企业（总部）',
    logoColor: 'violet',
    industry: 'HR SaaS & 人工智能服务',
    size: '1000-2000人',
    activePositions: 15,
    candidatesCount: 1234,
    unprocessedResumes: 24,
    interviewRate: 85
  },
  {
    id: 'comp_beijing',
    name: '演示企业（分部甲）',
    logoColor: 'emerald',
    industry: 'IT咨询与技术服务',
    size: '100-499人',
    activePositions: 8,
    candidatesCount: 248,
    unprocessedResumes: 5,
    interviewRate: 78
  },
  {
    id: 'comp_shanghai',
    name: '演示企业（分部乙）',
    logoColor: 'royal',
    industry: '高端人才寻访',
    size: '50-99人',
    activePositions: 5,
    candidatesCount: 164,
    unprocessedResumes: 2,
    interviewRate: 82
  }
];

export const INITIAL_USERS: UserAccount[] = [
  {
    id: 'user_demoHr',
    name: '演示成员02 (Demo HR)',
    phone: '10000000013',
    email: 'person15@example.invalid',
    associatedEnterpriseIds: ['comp_demo_hq', 'comp_beijing', 'comp_shanghai']
  },
  {
    id: 'user_demo2',
    name: '演示成员01',
    phone: '10000000012',
    email: 'person16@example.invalid',
    associatedEnterpriseIds: ['comp_demo_hq']
  }
];

export const INITIAL_POSITIONS: JobPosition[] = [
  {
    id: 'pos_pm_senior',
    title: '高级产品经理 (千万级日活方向)',
    department: 'HR SaaS产品中心',
    location: '北京/总部',
    type: '全职',
    salary: '25k - 35k · 15薪',
    status: '招募中',
    applicantsCount: 18,
    publishDate: '2026-06-20',
    headcount: 2,
    pendingParseCount: 2,
    pendingScreenCount: 5,
    aiRecommendedCount: 4,
    suspectedDuplicateCount: 3,
    averageAiScore: 84,
    updateTime: '2026-06-25 18:30',
    promptTemplate: '重点提取千万级日活/大流量平台产品设计、A/B测试、漏斗流失归因等商业化和运营增长实战经验，按极简模块规范提炼。',
    jdText: `岗位职责：
1. 负责世纪云猎核心 HR SaaS 协同产品线及增长方向的产品规划和核心功能设计；
2. 深度分析招聘与交付痛点，主导千万级用户生命周期、流失漏斗分析及A/B测试设计，推动核心留存增长；
3. 协调研发、设计和运营跨部门团队，确保高品质产品准时上线落地。

任职要求：
1. 本科及以上学历，计算机或人力资源管理相关专业优先；
2. 3-5年互联网或SaaS产品经验，具备完整千万级日活大流量产品从0到1生命周期实战背景；
3. 数据敏锐度极高，精通SQL、Python及常用漏斗归因分析工具；
4. 优秀的跨团队协作及极强的抗压能力。`,
    requirements: ['3-5年产品经理经验', '熟练掌握 A/B 测试与漏斗分析', '有过千万级日活产品主导经验', '计算机相关专业背景优先'],
    highlights: ['核心业务团队', '高成长空间', '扁平管理', '15薪福利待遇'],
    talentPortrait: {
      education: '双一流本科及以上，计算机/软件工程专业优先',
      skills: ['Axure', 'PRD', 'A/B 测试', 'SQL', 'Python数据分析'],
      experience: '大型C端大流量平台或头部SaaS大厂3-5年核心主导经验',
      personality: '自驱力强、逻辑缜密、极强的沟通表达与协调统筹能力'
    },
    screeningRules: {
      hardConditions: ['本科及以上学历', '3年以上工作经验'],
      softConditions: ['高稳定性', '出色的产品Owner意识'],
      bonusPoints: ['有名企大厂背景', '熟练掌握Python等数据分析手段'],
      dealbreakers: ['跳槽极其频繁(如近2年有3次跳槽经历)', '学历或工作背景造假'],
      weights: {
        '技能匹配': 35,
        '经验契合': 30,
        '稳定性': 15,
        '行业背景': 20
      }
    },
    recruitingStages: ['HR简历筛选', 'AI面试', 'HR面试', '业务部门简历筛选', '业务部门面试', 'Offer', '待入职'],
    recruitingStageConfigs: [
      { stage: 'HR简历筛选' },
      { stage: 'AI面试', meetingMode: 'online', bookingMode: 'candidate-select', interviewerAssignment: 'auto-pool' },
      { stage: 'HR面试', meetingMode: 'online', bookingMode: 'candidate-select', interviewerAssignment: 'auto-pool' },
      { stage: '业务部门简历筛选' },
      { stage: '业务部门面试', meetingMode: 'offline', offlineAddress: '虚构园区·产品中心会议室', bookingMode: 'candidate-select', interviewerAssignment: 'auto-pool' },
      { stage: 'Offer' },
      { stage: '待入职' }
    ],
    recruitingFlowTemplateId: 'flow-standard',
    resumeTemplateId: 'resume-product',
    resumeTemplateName: '产品/运营岗位简历模板',
    cloudHuntSynced: true
  },
  {
    id: 'pos_java_senior',
    title: '高级后端开发工程师 (Java/Go)',
    department: 'HR SaaS终端研发中心',
    location: '北京/总部',
    type: '全职',
    salary: '35k - 60k · 16薪',
    status: '招募中',
    applicantsCount: 12,
    publishDate: '2026-06-21',
    headcount: 3,
    pendingParseCount: 1,
    pendingScreenCount: 4,
    aiRecommendedCount: 3,
    suspectedDuplicateCount: 2,
    averageAiScore: 81,
    updateTime: '2026-06-25 19:15',
    promptTemplate: '重点提取微服务重构、分布式架构设计、Redis/Kafka高吞吐调优、海量查重计算以及解决服务雪崩等高并发底层攻坚履历。',
    jdText: `岗位职责：
1. 负责招聘 SaaS 系统的微服务架构设计与高可用后端开发，主导高并发场景性能调优；
2. 编写高质量、高可维护性的代码，解决服务雪崩、高频查重计算等分布式架构设计难题。

任职要求：
1. 5年以上后端开发经验，熟练掌握 Java/Go 二者之一；
2. 精通 Spring Cloud / gRPC 等微服务技术栈，具备大型高并发系统调优实战经验。`,
    requirements: ['5年以上后端经验', '熟练掌握微服务架构与中间件高可用', '有大并发量调优实战'],
    highlights: ['核心高并发平台', '卓越研发团队', '高薪激励'],
    recruitingStages: ['HR简历筛选', 'AI面试', 'HR面试', '业务部门简历筛选', '业务部门面试', '业务部门面试', 'Offer', '待入职'],
    recruitingStageConfigs: [
      { stage: 'HR简历筛选' },
      { stage: 'AI面试', meetingMode: 'online', bookingMode: 'candidate-select', interviewerAssignment: 'auto-pool' },
      { stage: 'HR面试', meetingMode: 'online', bookingMode: 'candidate-select', interviewerAssignment: 'auto-pool' },
      { stage: '业务部门简历筛选' },
      { stage: '业务部门面试', meetingMode: 'online', bookingMode: 'candidate-select', interviewerAssignment: 'auto-pool' },
      { stage: '业务部门面试', meetingMode: 'offline', offlineAddress: '虚构园区·技术评审室', bookingMode: 'candidate-select', interviewerAssignment: 'auto-pool' },
      { stage: 'Offer' },
      { stage: '待入职' }
    ],
    recruitingFlowTemplateId: 'flow-tech',
    resumeTemplateId: 'resume-tech',
    resumeTemplateName: '研发技术岗位简历模板',
    cloudHuntSynced: true
  },
  {
    id: 'pos_fe_expert',
    title: '前端架构专家',
    department: '架构演进小组',
    location: '北京/总部',
    type: '全职',
    salary: '30k - 50k · 15薪',
    status: '招募中',
    applicantsCount: 8,
    publishDate: '2026-06-22',
    headcount: 1,
    pendingParseCount: 0,
    pendingScreenCount: 3,
    aiRecommendedCount: 2,
    suspectedDuplicateCount: 1,
    averageAiScore: 88,
    updateTime: '2026-06-25 15:00',
    promptTemplate: '重点筛选微前端底座方案、大文件高吞吐渲染渲染调优、Canvas协同大画板、低代码渲染引擎和工程化工具链重构等专家级项目经验。',
    jdText: `岗位职责：
1. 负责世纪云猎极简工作台、低代码渲染引擎及工程化骨架底座的搭建与持续演进；
2. 沉淀核心高可用前端轮子，解决微前端及大文件预览性能痛点。`,
    requirements: ['5年以上前端研发经验', '精通 React/Vue 及微前端架构', '具备出色工程化架构及重构实战'],
    highlights: ['技术攻坚组', '高额年终激励'],
    recruitingStages: ['HR简历筛选', 'HR面试', '业务部门简历筛选', '业务部门面试', 'Offer', '待入职'],
    recruitingStageConfigs: [
      { stage: 'HR简历筛选' },
      { stage: 'HR面试', meetingMode: 'offline', offlineAddress: '虚构园区·架构会议室', bookingMode: 'hr-schedule', interviewerAssignment: 'manual' },
      { stage: '业务部门简历筛选' },
      { stage: '业务部门面试', meetingMode: 'online', bookingMode: 'candidate-select', interviewerAssignment: 'auto-pool' },
      { stage: 'Offer' },
      { stage: '待入职' }
    ],
    recruitingFlowTemplateId: 'flow-fast',
    resumeTemplateId: 'resume-tech',
    resumeTemplateName: '研发技术岗位简历模板',
    cloudHuntSynced: false
  }
];

const BASE_CANDIDATES: Candidate[] = [
  {
    id: 'cand_sample01',
    name: '样例01',
    position: '高级产品经理 (千万级日活方向)',
    avatar: '样',
    channel: '世纪云猎',
    phone: '10000000014',
    email: 'person17@example.invalid',
    status: 'resume_review',
    matchScore: 82,
    updateTime: '2024-05-21 10:28:30',
    skills: ['产品设计', '需求分析', '用户增长', '数据分析', 'Axure', 'PRD', '竞品分析', '项目管理', 'SQL', 'Python', 'A/B测试', '产品运营'],
    education: '示例院校05 · 计算机科学与技术本科',
    experience: '5年互联网产品经验，擅长用户增长和数据驱动的产品设计',

    lastCompany: '示例企业01',
    gender: '男',
    age: 29,
    city: '北京',
    workYears: 5,
    degree: '本科',
    major: '计算机科学与技术',

    resumeText: '虚构履历 · 样例01。模拟岗位实践、项目协作和相关专业技能，供招聘流程演示。',
    standardResumeText: '虚构履历 · 样例01。模拟岗位实践、项目协作和相关专业技能，供招聘流程演示。',
    projectExperience: ['千万级短视频推荐系统优化', '社群私域流量裂变平台'],
    industryTags: ['互联网', 'SaaS', '短视频', '内容社区'],
    talentTags: ['名校背景', '大厂背景', '用户增长', '千万级日活'],
    certificates: ['PMP项目管理认证'],
    languageSkills: ['英语流利', 'CET-6'],
    expectedCity: ['北京', '深圳'],
    expectedSalaryMin: 25,
    expectedSalaryMax: 35,
    availability: '2周内',
    jobSeekingStatus: '在职，考虑机会',
    lastActiveAt: '2026-06-25 18:00:00',
    lastContactAt: '2026-06-24 15:30:00',
    talentPoolStatus: '活跃可推荐',
    hasInterviewHistory: true,
    hasManagementExperience: true,
    positionLevel: '经理',

    educationHistory: [
      {
        school: '示例院校05',
        major: '计算机科学与技术',
        degree: '本科',
        period: '2015.09 - 2019.06'
      }
    ],
    workHistory: [
      {
        company: '示例企业01',
        position: '产品经理',
        period: '2021.06 - 至今',
        desc: '负责短视频、内容社区、社交方向的产品设计。带领产品团队攻坚千万级日活用户产品的核心增长指标。\n- 优化用户流失漏斗，通过个性化分发推荐和活动运营，提升新用户留存率达12%。\n- 主导过跨国协同的产品改版，解决多国法务、合规及服务器资源冲突。',
        achievements: '主导过千万级活跃产品从0到1研发并上线，实现拉新与商业化闭环。'
      },
      {
        company: '示例企业06',
        position: '产品经理',
        period: '2019.04 - 2021.05',
        desc: '负责搜索与AI应用工具类产品的矩阵设计，包括PRD撰写、竞品分析和敏捷项目管理。',
        achievements: '负责的核心工具包年新增独立活跃用户超300万。'
      }
    ],
    projectHistory: [
      {
        name: '千万级短视频推荐系统优化',
        role: '核心产品负责人',
        period: '2022.03 - 2023.08',
        desc: '主导短视频内容流的推荐算法优化，提升推荐准确度及用户黏性。',
        tech: 'Python, A/B Testing, Hadoop, Spark'
      },
      {
        name: '社群私域流量裂变平台',
        role: '产品主设计',
        period: '2021.07 - 2021.12',
        desc: '从0到1构建千万量级流量裂变闭环机制，涵盖裂变分销、卡券积分。',
        tech: 'Axure, SQL, ProcessOn, Python'
      }
    ],

    parseStatus: 'success',
    dedupStatus: 'no_repeat',
    aiSummary: '5年互联网产品经验，擅长用户增长和数据驱动的产品设计，有多个千万级用户产品从0到1落地经验。',
    aiHighlights: [
      '有多个千万级用户产品从0到1经验',
      '擅长数据分析与用户增长',
      '主导过跨部门协作项目落地'
    ],
    aiRisks: [
      '最近一份工作不足3年',
      '跳槽频率略高 (平均2-2.5年)'
    ],
    aiSkillsTags: ['产品设计', '需求分析', '用户增长', '数据分析', 'Axure', 'PRD', '项目管理'],
    aiIndustryTags: ['互联网', '内容社区', '短视频', 'SaaS'],
    completeness: 92,
    suggestedQuestions: [
      '请详细描述您负责的A产品从0到1的完整过程？',
      '在用户增长方面，您最成功的策略是什么？',
      '如何解决跨部门协作中的资源冲突问题？'
    ],

    taskID: 'SYNC-DEMO-01',
    syncTime: '2024-05-21 10:28:30',
    greetingsStatus: '已回复',
    commRounds: 3,
    lastCommTime: '2024-05-20 16:30',
    communications: [
      {
        sender: '云猎顾问-演示成员09',
        content: '你好样例01，看到你在示例企业01负责千万级产品留存，我们这边世纪云猎推荐的一个高级产品经理岗位和你的背景非常契合。不知道是否有兴趣了解一下？',
        time: '2024-05-20 15:10'
      },
      {
        sender: '候选人-样例01',
        content: '你好，可以发一下具体的JD看看，最近正好在看新机会。',
        time: '2024-05-20 15:45'
      },
      {
        sender: '云猎顾问-演示成员09',
        content: '好的，已通过Boss直聘给您投递岗位了，简历已同步至我司协同ATS中，您可以留意后续面试电话和邮件！',
        time: '2024-05-20 16:30'
      }
    ],
    historyVersions: [
      { version: 'V2', date: '2024-05-21 10:28', source: '当前版本' },
      { version: 'V1', date: '2024-04-18 09:15', source: 'Boss直聘下载' }
    ],
    activityTimeline: [
      { title: '简历通过世纪云猎接口自动同步', operator: '云猎接口', time: '2026-06-24 10:28' },
      { title: 'AI智能简历解析成功', operator: 'AI系统', time: '2026-06-24 10:29' },
      { title: 'AI自动查重：全局无重复候选人', operator: 'AI查重服务', time: '2026-06-24 10:29' }
    ]
  },
  {
    id: 'cand_sample02',
    name: '样例02',
    position: '高级后端开发工程师 (Java/Go)',
    avatar: '样',
    channel: '世纪云猎',
    phone: '10000000015',
    email: 'person18@example.invalid',
    status: 'resume_review',
    matchScore: 86,
    updateTime: '2026-06-24 11:15:00',
    skills: ['Java', 'Spring Cloud', 'Go', 'Kubernetes', 'Redis', 'MySQL', '架构设计'],
    education: '示例院校01 · 软件工程本科',
    experience: '6年大厂后端经验，主导过高并发分布式系统搭建与架构演进',

    lastCompany: '示例企业01',
    gender: '男',
    age: 30,
    city: '北京',
    workYears: 6,
    degree: '本科',
    major: '软件工程',

    resumeText: '虚构履历 · 样例02。模拟岗位实践、项目协作和相关专业技能，供招聘流程演示。',
    standardResumeText: '虚构履历 · 样例02。模拟岗位实践、项目协作和相关专业技能，供招聘流程演示。',
    projectExperience: ['百G核心Redis缓存降级重构', '高并发交易核心基础架构演进'],
    industryTags: ['互联网', '支付/金融', '基础架构'],
    talentTags: ['技术攻坚', '高并发专家', '大厂背景', '高稳定性'],
    certificates: ['AWS Certified Solutions Architect'],
    languageSkills: ['英语熟练'],
    expectedCity: ['北京'],
    expectedSalaryMin: 35,
    expectedSalaryMax: 60,
    availability: '1个月内',
    jobSeekingStatus: '在职，积极求职',
    lastActiveAt: '2026-06-26 09:15:00',
    lastContactAt: '2026-06-25 10:00:00',
    talentPoolStatus: '活跃可推荐',
    hasInterviewHistory: false,
    hasManagementExperience: false,
    positionLevel: '高级专员',

    educationHistory: [
      {
        school: '示例院校01',
        major: '软件工程',
        degree: '本科',
        period: '2016.09 - 2020.06'
      }
    ],
    workHistory: [
      {
        company: '示例企业01',
        position: '高级开发工程师',
        period: '2022.05 - 至今',
        desc: '负责支付、交易和高并发核心基础架构演进，承载过5万QPS极限场景。\n- 编写服务自愈及雪崩容灾脚本，高可用稳定性达99.99%。\n- 主导了百G核心Redis缓存降级重构，极大节约计算存储资源。',
        achievements: '荣获部门2024年度「卓越技术骨干」称号。'
      }
    ],
    parseStatus: 'success',
    dedupStatus: 'no_repeat',
    aiSummary: '6年大厂开发经验，熟练微服务高并发核心技术，架构设计能力扎实，有优秀的硬核分布式技术沉淀。',
    aiHighlights: ['熟练掌握高并发核心底座', '具有大型微服务容灾演进经验'],
    aiRisks: ['期望薪资高'],
    aiSkillsTags: ['Java', 'Go', 'Spring Cloud', 'K8s', 'Redis'],
    aiIndustryTags: ['互联网', '支付/金融', '基础架构'],
    completeness: 88,
    suggestedQuestions: ['在大吞吐量高并发架构下，如何确保高可靠性查重设计？'],
    taskID: 'SYNC-DEMO-02',
    syncTime: '2026-06-24 11:15:00',
    activityTimeline: [
      { title: '简历通过世纪云猎接口自动同步', operator: '云猎接口', time: '2026-06-24 11:15' }
    ]
  },
  {
    id: 'cand_sample03',
    name: '样例03',
    position: '高级产品经理 (千万级日活方向)',
    avatar: '样',
    channel: '世纪云猎',
    phone: '10000000014', // Same phone as Sample 01 to trigger duplication!
    email: 'person19@example.invalid',
    status: 'resume_review',
    matchScore: 79,
    updateTime: '2026-06-24 12:10:00',
    skills: ['产品运营', '数据漏斗', 'Axure', '用户体验', 'SaaS', '电商'],
    education: '示例院校06 · 信息管理本科',
    experience: '4年示例企业10电商产品背景，擅长私域裂变与数据分析',

    lastCompany: '示例企业10',
    gender: '女',
    age: 27,
    city: '上海',
    workYears: 4,
    degree: '本科',
    major: '信息管理与信息系统',

    resumeText: '虚构履历 · 样例03。模拟岗位实践、项目协作和相关专业技能，供招聘流程演示。',
    standardResumeText: '虚构履历 · 样例03。模拟岗位实践、项目协作和相关专业技能，供招聘流程演示。',
    projectExperience: ['示例企业13营销主会场活动裂变方案', '新客获取裂变卡券系统'],
    industryTags: ['电商', '零售', '互联网', 'SaaS'],
    talentTags: ['名校背景', '示例企业14背景', '社交裂变', '漏斗转化'],
    certificates: ['高级系统规划师'],
    languageSkills: ['英语口语流利', 'CET-6'],
    expectedCity: ['上海', '杭州'],
    expectedSalaryMin: 20,
    expectedSalaryMax: 30,
    availability: '1周内',
    jobSeekingStatus: '在职，积极求职',
    lastActiveAt: '2026-06-25 14:20:00',
    lastContactAt: '2026-06-24 16:00:00',
    talentPoolStatus: '已推荐岗位',
    hasInterviewHistory: true,
    hasManagementExperience: false,
    positionLevel: '专员',

    workHistory: [
      {
        company: '示例企业10',
        position: '产品经理',
        period: '2020.07 - 2024.03',
        desc: '负责示例企业13某营销主会场活动裂变、卡券和新客获取，实现多波段销量提升。'
      }
    ],
    parseStatus: 'success',
    dedupStatus: 'suspected', // Suspected repeat
    similarityScore: 92,
    duplicatedWithId: 'cand_sample01',
    aiSummary: '4年示例企业14电商营销产品背景。与系统已有顾问「样例01」在手机号、最近意向极其重合，疑似同一人或高危弱关联。',
    aiHighlights: ['示例企业14电商团队核心主创', '熟稔活动漏斗与社交裂变闭环'],
    aiRisks: ['疑似重复简历', '存在多平台关联投递'],
    aiSkillsTags: ['产品运营', '营销漏斗', 'Axure', '数据分析'],
    aiIndustryTags: ['电商', '零售', '互联网'],
    completeness: 85,
    suggestedQuestions: ['请结合您在示例企业14的裂变案例，谈一谈如何设计可溯源的用户推荐链路？'],
    taskID: 'SYNC-DEMO-03',
    syncTime: '2026-06-24 12:10:00'
  },
  {
    id: 'cand_sample04',
    name: '样例04',
    position: '高级后端开发工程师 (Java/Go)',
    avatar: '样',
    channel: '手动录入',
    phone: '10000000016',
    email: 'person20@example.invalid',
    status: 'interview',
    matchScore: 92,
    updateTime: '2026-06-23 15:30:00',
    skills: ['Java', 'MySQL', 'Elasticsearch', 'Redis', 'Kafka', '分布式'],
    education: '示例院校07 · 计算机学士',
    experience: '4年示例企业16底层高吞吐中间件研发架构经验',

    lastCompany: '示例企业11',
    gender: '男',
    age: 28,
    city: '北京',
    workYears: 4,
    degree: '本科',
    major: '计算机科学与技术',

    resumeText: '虚构履历 · 样例04。模拟岗位实践、项目协作和相关专业技能，供招聘流程演示。',
    standardResumeText: '虚构履历 · 样例04。模拟岗位实践、项目协作和相关专业技能，供招聘流程演示。',
    projectExperience: ['自研消息中间件高吞吐重构项目', '海量数据存储及高低频隔离演演进'],
    industryTags: ['云基础架构', '电信', '企业软件', '中间件'],
    talentTags: ['清华背景', '示例企业16大厂', '中间件专家', '高并发'],
    certificates: ['红帽认证系统管理员(RHCSA)'],
    languageSkills: ['英语无障碍交流'],
    expectedCity: ['北京', '上海'],
    expectedSalaryMin: 30,
    expectedSalaryMax: 45,
    availability: '立即到岗',
    jobSeekingStatus: '离职，正在求职',
    lastActiveAt: '2026-06-26 10:30:00',
    lastContactAt: '2026-06-25 14:00:00',
    talentPoolStatus: '待联系',
    hasInterviewHistory: true,
    hasManagementExperience: false,
    positionLevel: '高级专员',

    workHistory: [
      {
        company: '示例企业11',
        position: '后端开发工程师',
        period: '2022.07 - 2026.04',
        desc: '负责自研消息中间件高吞吐量架构设计、高低频隔离以及海量存储核心重构。'
      }
    ],
    parseStatus: 'success',
    dedupStatus: 'no_repeat',
    aiSummary: '4年清华本科学历，示例企业16硬核研发背景。技术非常扎实，对中间件和分布式底层理解深厚。',
    aiHighlights: ['学历极为优秀', '示例企业16底层高性能组件背景'],
    aiRisks: ['沟通能力偏学术极简'],
    aiSkillsTags: ['Java', '中间件', 'Kafka', 'Elasticsearch'],
    aiIndustryTags: ['云基础架构', '电信', '企业软件'],
    completeness: 90,
    suggestedQuestions: ['在超高QPS场景下，你的消息中间件是怎么进行负载分发和避免背压雪崩的？']
  },
  {
    id: 'cand_sample05',
    name: '样例05',
    position: '前端架构专家',
    avatar: '样',
    channel: '手动录入',
    phone: '10000000017',
    email: 'person21@example.invalid',
    status: 'pending_review',
    matchScore: 0,
    updateTime: '2026-06-24 14:00:00',
    skills: ['React', 'TypeScript', 'Web Workers', 'Performance Tuning'],
    education: '示例院校08 · 软件工程本科',
    experience: '5年示例企业15前沿体验技术部专家，长期负责核心渲染效率攻坚',

    lastCompany: '示例企业02',
    gender: '男',
    age: 30,
    city: '深圳',
    workYears: 5,
    degree: '本科',
    major: '软件工程',

    resumeText: '虚构履历 · 样例05。模拟岗位实践、项目协作和相关专业技能，供招聘流程演示。',
    standardResumeText: '虚构履历 · 样例05。模拟岗位实践、项目协作和相关专业技能，供招聘流程演示。',
    projectExperience: ['示例企业15会议前端性能攻坚及架构演进', 'Canvas大画板多人协同渲染系统重构'],
    industryTags: ['互联网', '协同办公', '音视频'],
    talentTags: ['浙大科班', '示例企业15专家', '前端大画板', '渲染效率'],
    certificates: ['软件设计师'],
    languageSkills: ['CET-6'],
    expectedCity: ['深圳', '广州'],
    expectedSalaryMin: 35,
    expectedSalaryMax: 50,
    availability: '1个月内',
    jobSeekingStatus: '在职，考虑机会',
    lastActiveAt: '2026-06-24 16:00:00',
    lastContactAt: '2026-06-23 11:00:00',
    talentPoolStatus: '活跃可推荐',
    hasInterviewHistory: false,
    hasManagementExperience: true,
    positionLevel: '主管',

    workHistory: [
      {
        company: '示例企业02',
        position: '资深前端工程师',
        period: '2021.04 - 至今',
        desc: '主导示例企业15会议前端性能攻坚与Canvas大画板多人协同渲染系统重构。'
      }
    ],
    parseStatus: 'pending', // Pending parsing to showcase parsing workflow
    dedupStatus: 'no_repeat',
    aiSummary: '简历尚在智能解析队列中，当前排队位置：第2位。系统已准备启动弱关联高精度查重。'
  }
];


const DEMO_NAMES = ['样例15','样例16','样例17','样例18','样例19','样例20','样例21','样例22','样例23','样例24','样例25','样例26','样例27','样例28','样例29','样例30','样例31','样例32','样例33','样例34','样例35','样例36','样例37','样例38'];
const DEMO_CHANNELS: Candidate['channel'][] = ['Boss直聘','猎聘','智联招聘','员工内推','官网投递','世纪云猎','手动录入','批量导入'];
const DEMO_STATUSES: Candidate['status'][] = ['resume_review','interview','interview','interview','offer','pending_review','interview','resume_review'];

const DEMO_EXTRA_CANDIDATES: Candidate[] = DEMO_NAMES.map((name, index) => {
  const base = BASE_CANDIDATES[index % BASE_CANDIDATES.length];
  const position = INITIAL_POSITIONS[index % INITIAL_POSITIONS.length];
  const score = 72 + ((index * 7) % 24);
  const status = DEMO_STATUSES[index % DEMO_STATUSES.length];
  const previousPosition = INITIAL_POSITIONS[(index + 1) % INITIAL_POSITIONS.length];
  const previousScore = Math.max(60, score - 8 + (index % 6));
  return {
    ...base,
    id: `cand_demo_${String(index + 1).padStart(2, '0')}`,
    name,
    avatar: name.slice(0, 1),
    position: position.title,
    channel: DEMO_CHANNELS[index % DEMO_CHANNELS.length],
    phone: `1000030${String(index + 1).padStart(4,'0')}`,
    email: `demo${String(index + 1).padStart(2, '0')}@example.invalid`,
    status,
    matchScore: score,
    aiResumeScore: Math.min(97, score + (index % 5)),
    aiInterviewScore: status === 'interview' || status === 'offer' ? 75 + ((index * 5) % 20) : undefined,
    updateTime: `2026-08-${String(14 - (index % 7)).padStart(2, '0')} ${String(9 + (index % 8)).padStart(2, '0')}:${index % 2 ? '30' : '00'}`,
    lastCompany: ['示例企业01','示例企业02','示例企业03','示例企业04','示例企业05','示例企业06','示例企业07','示例企业08'][index % 8],
    currentPosition: position.title.replace(/[（(].*$/, ''),
    city: index % 3 === 0 ? '上海' : index % 3 === 1 ? '北京' : '深圳',
    workYears: 3 + (index % 7),
    education: ['示例院校06 · 计算机硕士','示例院校04 · 软件工程本科','示例院校08 · 计算机本科','示例院校09 · 信息管理硕士'][index % 4],
    experience: `${3 + (index % 7)}年相关岗位经验，具备完整项目交付与跨团队协作经验。`,
    aiSummary: `演示候选人：AI 简历匹配 ${score} 分。可用于批量邀约、流程自动推进、业务部门简历筛选、Offer 及评价闭环演示。`,
    parseStatus: 'success',
    dedupStatus: index % 9 === 0 ? 'suspected' : 'no_repeat',
    talentPoolStatus: index % 4 === 0 ? '已推荐岗位' : '活跃可推荐',
    lastActiveAt: `2026-08-${String(14 - (index % 5)).padStart(2, '0')} 10:00:00`,
    lastContactAt: index % 3 === 0 ? `2026-08-${String(13 - (index % 4)).padStart(2, '0')} 15:30:00` : undefined,
    positionRelations: [
      { positionId: position.id, positionTitle: position.title, department: position.department, location: position.location, aiScore: Math.min(97, score + (index % 5)), matchRate: score, stageStatus: '当前岗位', owner: '招聘HR', updatedTime: `2026-08-${String(14 - (index % 7)).padStart(2, '0')} 10:00:00` },
      { positionId: previousPosition.id, positionTitle: previousPosition.title, department: previousPosition.department, location: previousPosition.location, aiScore: previousScore, matchRate: Math.max(58, previousScore - 3), stageStatus: index % 2 === 0 ? '历史投递 · 已结束' : 'AI匹配记录', owner: '招聘HR', updatedTime: `2026-07-${String(20 - (index % 9)).padStart(2, '0')} 16:30:00` }
    ]
  };
});

export const INITIAL_CANDIDATES: Candidate[] = [...BASE_CANDIDATES, ...DEMO_EXTRA_CANDIDATES];

export const INITIAL_SYNC_RECORDS: SyncRecord[] = [
  {
    id: 'sync_1',
    syncTime: '2026-06-24 10:28:30',
    taskID: 'SYNC-DEMO-01',
    candidateID: 'cand_sample01',
    candidateName: '样例01',
    sourcePlatform: 'Boss直聘',
    position: '高级产品经理 (千万级日活方向)',
    syncStatus: 'success',
    parseStatus: 'success',
    dedupStatus: 'no_repeat',
    onboardStatus: 'filed'
  },
  {
    id: 'sync_2',
    syncTime: '2026-06-24 11:15:00',
    taskID: 'SYNC-DEMO-02',
    candidateID: 'cand_sample02',
    candidateName: '样例02',
    sourcePlatform: 'Boss直聘',
    position: '高级后端开发工程师 (Java/Go)',
    syncStatus: 'success',
    parseStatus: 'success',
    dedupStatus: 'no_repeat',
    onboardStatus: 'filed'
  },
  {
    id: 'sync_3',
    syncTime: '2026-06-24 12:10:00',
    taskID: 'SYNC-DEMO-03',
    candidateID: 'cand_sample03',
    candidateName: '样例03',
    sourcePlatform: 'Boss直聘',
    position: '高级产品经理 (千万级日活方向)',
    syncStatus: 'success',
    parseStatus: 'success',
    dedupStatus: 'suspected',
    onboardStatus: 'none'
  },
  {
    id: 'sync_4',
    syncTime: '2026-06-24 14:02:11',
    taskID: 'SYNC-DEMO-04',
    candidateID: '---',
    candidateName: '样例08',
    sourcePlatform: '猎聘',
    position: '高级后端开发工程师 (Java/Go)',
    syncStatus: 'failed',
    parseStatus: 'pending',
    dedupStatus: 'no_repeat',
    onboardStatus: 'none',
    failReason: '原始简历文件损坏 (Corrupted PDF Stream)'
  },
  {
    id: 'sync_5',
    syncTime: '2026-06-24 14:15:32',
    taskID: 'SYNC-DEMO-05',
    candidateID: '---',
    candidateName: '未知客户',
    sourcePlatform: '智联招聘',
    position: '前端架构专家',
    syncStatus: 'failed',
    parseStatus: 'pending',
    dedupStatus: 'no_repeat',
    onboardStatus: 'none',
    failReason: '在线简历链接失效 (Token Expired)'
  }
];

const realCloudSyncs: HomeResumeRecord[] = [
  {
    id: 'hrr_1',
    candidateId: 'cand_sample01',
    candidateName: '样例01',
    source: 'Boss直聘',
    importMethod: '云猎同步',
    fileName: '样例01_示例院校05_简历.pdf',
    jobTitle: '高级产品经理 (千万级日活方向)',
    syncTime: '2026-06-25 10:28:30',
    importTime: '2026-06-25 10:28:30',
    resumeUpdatedAt: '2026-06-25 10:28:30',
    parseStatus: '解析成功',
    duplicateStatus: '低重复',
    duplicateRate: 12,
    aiScore: 82,
    matchScore: 82,
    aiConclusion: '推荐面试',
    processStatus: '简历筛选'
  },
  {
    id: 'hrr_2',
    candidateId: 'cand_sample02',
    candidateName: '样例02',
    source: 'Boss直聘',
    importMethod: '云猎同步',
    fileName: '样例02_后端开发_简历.pdf',
    jobTitle: '高级后端开发工程师 (Java/Go)',
    syncTime: '2026-06-25 11:15:00',
    importTime: '2026-06-25 11:15:00',
    resumeUpdatedAt: '2026-06-25 11:15:00',
    parseStatus: '解析成功',
    duplicateStatus: '低重复',
    duplicateRate: 15,
    aiScore: 86,
    matchScore: 86,
    aiConclusion: '强烈推荐',
    processStatus: '简历筛选'
  },
  {
    id: 'hrr_3',
    candidateId: 'cand_sample03',
    candidateName: '样例03',
    source: 'Boss直聘',
    importMethod: '云猎同步',
    fileName: '样例03_产品经理_简历.pdf',
    jobTitle: '高级产品经理 (千万级日活方向)',
    syncTime: '2026-06-25 12:10:00',
    importTime: '2026-06-25 12:10:00',
    resumeUpdatedAt: '2026-06-25 12:10:00',
    parseStatus: '解析成功',
    duplicateStatus: '疑似重复',
    duplicateRate: 92,
    aiScore: 79,
    matchScore: 79,
    aiConclusion: '待人工确认',
    processStatus: '新候选人'
  }
];

const realImports: HomeResumeRecord[] = [
  {
    id: 'hrr_4',
    candidateId: 'cand_sample04',
    candidateName: '样例04',
    source: '手动录入',
    importMethod: '手动录入',
    fileName: '样例04_示例院校07_简历.pdf',
    jobTitle: '高级后端开发工程师 (Java/Go)',
    importTime: '2026-06-25 15:30:00',
    resumeUpdatedAt: '2026-06-25 15:30:00',
    parseStatus: '解析成功',
    duplicateStatus: '低重复',
    duplicateRate: 10,
    aiScore: 92,
    matchScore: 92,
    aiConclusion: '强烈推荐',
    processStatus: '面试'
  },
  {
    id: 'hrr_5',
    candidateId: 'cand_sample05',
    candidateName: '样例05',
    source: '批量导入',
    importMethod: '批量导入',
    fileName: '样例05_前端架构专家_简历.docx',
    jobTitle: '前端架构专家',
    importTime: '2026-06-25 14:00:00',
    resumeUpdatedAt: '2026-06-25 14:00:00',
    parseStatus: '待解析',
    duplicateStatus: '低重复',
    processStatus: '新候选人'
  }
];

const padCloudSyncs: HomeResumeRecord[] = Array.from({ length: 84 }, (_, i) => {
  const index = i + 1;
  let parseStatus: HomeResumeRecord['parseStatus'] = '解析成功';
  let duplicateStatus: HomeResumeRecord['duplicateStatus'] = '低重复';
  let duplicateRate = 10;
  let aiScore = 72;
  let matchScore = 72;
  let aiConclusion: HomeResumeRecord['aiConclusion'] = '推荐面试';
  let failureReason: string | undefined = undefined;

  if (index >= 1 && index <= 12) {
    parseStatus = '待解析';
  } else if (index === 13 || index === 14) {
    parseStatus = index === 13 ? '解析中' : '解析失败';
    failureReason = index === 14 ? '原始文件损坏 (Corrupted Stream)' : undefined;
  } else if (index === 15 || index === 16) {
    duplicateStatus = '疑似重复';
    duplicateRate = 75;
  } else if (index >= 17 && index <= 25) {
    aiScore = 84;
    matchScore = 84;
    aiConclusion = '强烈推荐';
  }

  return {
    id: `hrr_cs_${index}`,
    candidateId: `cand_gen_cs_${index}`,
    candidateName: `同步样例-${index}`,
    source: index % 2 === 0 ? 'Boss直聘' : '猎聘',
    importMethod: '云猎同步',
    fileName: `云猎简历-${index}.pdf`,
    jobTitle: index % 3 === 0 ? '高级后端开发工程师 (Java/Go)' : (index % 3 === 1 ? '高级产品经理 (千万级日活方向)' : '前端架构专家'),
    syncTime: `2026-06-25 08:${String(10 + index % 40).padStart(2, '0')}:00`,
    importTime: `2026-06-25 08:${String(10 + index % 40).padStart(2, '0')}:00`,
    resumeUpdatedAt: '2026-06-25',
    parseStatus,
    duplicateStatus,
    duplicateRate,
    aiScore: parseStatus === '解析成功' ? aiScore : undefined,
    matchScore: parseStatus === '解析成功' ? matchScore : undefined,
    aiConclusion: parseStatus === '解析成功' ? aiConclusion : undefined,
    processStatus: '新候选人',
    failureReason
  };
});

const padImports: HomeResumeRecord[] = Array.from({ length: 16 }, (_, i) => {
  const index = i + 1;
  let parseStatus: HomeResumeRecord['parseStatus'] = '解析成功';
  let duplicateStatus: HomeResumeRecord['duplicateStatus'] = '低重复';
  let duplicateRate = 5;
  let aiScore = 75;
  let matchScore = 75;
  let aiConclusion: HomeResumeRecord['aiConclusion'] = '推荐面试';
  let failureReason: string | undefined = undefined;

  if (index === 1) {
    parseStatus = '待解析';
  } else if (index === 2) {
    duplicateStatus = '高重复';
    duplicateRate = 85;
  } else if (index === 3 || index === 4) {
    aiScore = 82;
    matchScore = 82;
    aiConclusion = '强烈推荐';
  }

  return {
    id: `hrr_im_${index}`,
    candidateId: `cand_gen_im_${index}`,
    candidateName: `导入样例-${index}`,
    source: index % 2 === 0 ? '手动录入' : '批量导入',
    importMethod: index % 2 === 0 ? '手动录入' : '批量导入',
    fileName: `手动上传_简历_${index}.docx`,
    jobTitle: index % 2 === 0 ? '高级后端开发工程师 (Java/Go)' : '高级产品经理 (千万级日活方向)',
    importTime: `2026-06-25 14:${String(10 + index % 40).padStart(2, '0')}:00`,
    resumeUpdatedAt: '2026-06-25',
    parseStatus,
    duplicateStatus,
    duplicateRate,
    aiScore: parseStatus === '解析成功' ? aiScore : undefined,
    matchScore: parseStatus === '解析成功' ? matchScore : undefined,
    aiConclusion: parseStatus === '解析成功' ? aiConclusion : undefined,
    processStatus: '新候选人',
    failureReason
  };
});

export const INITIAL_HOME_RESUME_RECORDS: HomeResumeRecord[] = [
  ...realCloudSyncs,
  ...realImports,
  ...padCloudSyncs,
  ...padImports
];
