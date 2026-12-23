// src/frontend/app/src/types/subjects.ts
// MINI-HOME 模块：受试记录与报告契约 TS 类型
// 对齐 docs/modules/mini-home-api-and-sequence.md §3
// 字段一律 camelCase，与后端 proto json_name 对齐

// 旅程状态枚举（契约附录 A；10 态）
export type JourneyStatus =
  | 'REGISTERED'
  | 'SURVEYED'
  | 'TESTING'
  | 'TESTED'
  | 'REPORTED'
  | 'PENDING_FOLLOW_UP'
  | 'RESERVED'
  | 'VERIFIED'
  | 'PURCHASED'
  | 'CLOSED'

// 筛查记录（GET /subjects/my-records 响应，契约 §3.1）
export interface SubjectRecord {
  subjectId: number
  subjectNo: string
  activityCode: string
  activityName: string
  activityPlaceName: string
  activityAddress: string
  activityStartDate: string // RFC3339
  activityEndDate: string // RFC3339
  journeyStatus: JourneyStatus
  createdAt: string // RFC3339
  hasAnswer: boolean
  levelCode: string // hasAnswer=false 时为空串
  levelName: string // 如"听力健康"
  nextRoute: string // good | doctor，hasAnswer=false 时为空串
}

// 记录列表响应（契约 §3.1）
export interface ListMyRecordsResponse {
  records: SubjectRecord[]
}

// 报告作答详情（契约 §3.2 ReportAnswer）
export interface ReportAnswer {
  itemId: number
  problemId: number
  title: string
  questionType: string // SINGLE | MULTIPLE | TEXT
  value: string // JSON 串，按题型解析
  sortOrder: number
  valueDisplay?: string // 展示文案（选项值已映射为选项文案；TEXT 为原文）
}

// 筛查地点（契约 §3.2 ScreeningLocation）
export interface ScreeningLocation {
  placeName: string
  address: string
  latitude: number // 无地点时为 0
  longitude: number // 无地点时为 0
}

// 听力图单点（频率-阈值；掩蔽/应答状态用于绘制符号体系）
export interface AudiogramPoint {
  freqHz: number // 频率(Hz)
  thresholdDb: number // 阈值(dB HL)
  maskingDb?: number // 掩蔽强度(dB)；缺省=未掩蔽
  maskingFreqHz?: number // 掩蔽噪声频率(Hz)；缺省=同本频
  responseStatus?: string // normal | no_response
}

// 听力图曲线（侧别 × 传导方式）
export interface AudiogramCurve {
  side: 'left' | 'right' // 左耳 | 右耳
  conduction: 'air' | 'bone' | 'soundfield' // 气导 | 骨导 | 声场
  points: AudiogramPoint[] // 测量点列表
}

// OAE 摘要（耳声发射通过/未通过计数；当前无侧别归因，仅展示总体统计）
export interface OaeSummary {
  dpGramPassCount: number // DP-Gram 通过次数
  dpGramFailCount: number // DP-Gram 未通过次数
  teOaeAcceptedCount: number // TEOAE 接受频带数
  teOaeRejectedCount: number // TEOAE 拒绝频带数
  hasData: boolean // 是否存在 OAE 数据
}

// 听力损失分级（WHO 1997，基于 PTA）
// WHO 等级：0=正常 ≤25，1=轻度 26-40，2=中度 41-55，3=中重度 56-70，4=重度 71-90，5=极重度 >90
export interface HearingLossGrade {
  leftPtaDb: number // 左耳 PTA（dB HL）
  rightPtaDb: number // 右耳 PTA（dB HL）
  leftWhoGrade: number // 左耳 WHO 等级
  rightWhoGrade: number // 右耳 WHO 等级
  leftGradeName: string // 左耳等级中文
  rightGradeName: string // 右耳等级中文
  overallWhoGrade: number // 综合等级（取较好耳）
  overallGradeName: string // 综合等级中文
  hasData: boolean // 是否存在听阈数据
}

// 报告详情响应（GET /subjects/{subjectId}/report，契约 §3.2）
export interface GetReportResponse {
  subjectId: number
  subjectNo: string
  activityName: string
  activityPlaceName: string
  activityAddress: string
  activityStartDate: string // RFC3339
  activityEndDate: string // RFC3339
  createdAt: string // RFC3339
  journeyStatus: JourneyStatus
  levelCode: string
  levelName: string
  totalScore: number
  advice: string // 前端必须文本渲染，禁止 v-html
  nextRoute: string
  answers: ReportAnswer[]
  screeningLocation: ScreeningLocation
  audiogramCurves?: AudiogramCurve[] // 听力图曲线（无数据时为空数组或 undefined）
  oaeSummary?: OaeSummary // OAE 摘要（无数据时 hasData=false）
  hearingLossGrade?: HearingLossGrade // 听力损失分级（无数据时 hasData=false）
}
