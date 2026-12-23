// src/frontend/app/src/types/survey.ts
// C 端问卷模块契约 TS 类型（对齐 docs/modules/que-c-mini-api-and-sequence.md §3）
// 字段一律 camelCase，与后端 proto json_name 对齐

// 题型（QUE Problem.question_type，契约 §3.2）
export type QuestionType = 'SINGLE' | 'MULTIPLE' | 'TEXT' | 'IMAGE' | 'COMPOSITE'

// 选项（脱敏后仅含 label/value，score 已被后端剥离，契约 §3.2）
export interface SurveyOption {
  label: string
  value: string
}

// COMPOSITE 字段（config.fields[]，契约 §3.2 / PRD F8；无 required，字段名 name 非 label）
export interface CompositeField {
  key: string
  name: string
  type: 'select' | 'text' | 'image'
  options?: SurveyOption[]
  // select 字段可选 minLen/maxLen 由前端 drawer 约定，QUE 不解析（契约 §5.4）
  minLen?: number
  maxLen?: number
}

// 问卷 item 的 UI 配置（config 是 JSON 字符串，前端解析后用此结构；scoring 段已被剥离）
export interface SurveyItemConfig {
  // 多选数量上下界（契约 §5.4；缺失则不限）
  minSelect?: number
  maxSelect?: number
  // 文本字数上下界（前端 drawer 默认 {minLen:0,maxLen:200}，上界 ≤2000）
  minLen?: number
  maxLen?: number
  // COMPOSITE 字段集合（仅 COMPOSITE 题有）
  fields?: CompositeField[]
}

// 问卷挂载题（契约 §3.2 SurveyItem）
export interface SurveyItem {
  itemId: number
  problemId: number
  sortOrder: number
  required: boolean
  title: string
  questionType: QuestionType
  // JSON 字符串：[{label,value}]（脱敏，无 score）
  options: string
  // JSON 字符串：UI 配置（脱敏，无 scoring 段）
  config: string
}

// 问卷快照（GetQuestionnaire 响应，契约 §3.2）
export interface SurveyQuestionnaireSnapshot {
  questionnaireId: number
  structVersion: number
  name: string
  items: SurveyItem[]
}

// ResolveActivity 响应（契约 §3.1）
export interface ActivityInfo {
  activityId: number
  activityName: string
  // 未配置问卷时为 0
  questionnaireId: number
  // 未配置问卷时为空串
  questionnaireName: string
  location: string
  // PUBLISHED | LOCKED（DRAFT 已被后端 412 拦截，不会到达前端）；未配置问卷时为空串
  questionnaireStatus: string
  // 本活动是否配置了问卷；false 时签到后跳过作答，直接同意 → 移步检测室
  // 显式读该字段分流，不从 questionnaireId === 0 推断（活动-问卷解耦，计划 203834）
  hasQuestionnaire: boolean
}

// CheckIn 响应（契约 §3.1）
export interface CheckInResponse {
  subjectId: number
  subjectNo: string
  // 未配置问卷时为 0
  questionnaireId: number
  // 与 ActivityInfo.hasQuestionnaire 同义
  hasQuestionnaire: boolean
  // 本活动答卷是否已提交（幂等命中老受试者时回查；新签到恒 false）
  // protojson 会省略零值字段，读取侧统一 !! 强转（计划 942720）
  answered?: boolean
  // 已提交时的分流去向 good/doctor（未提交为空串/缺省）
  nextRoute?: string
  // 知情同意是否已留痕（subject.consent_at 非空）
  consented?: boolean
}

// Consent 请求（契约 §3.1 / §4.3）
export interface ConsentRequest {
  subjectId: number
  agreed: boolean
  policyVersion: string
}

// Consent 响应（契约 §3.1）
export interface ConsentResponse {
  next: string
}

// 单题作答（契约 §3.3；value = 原生作答的 JSON.stringify）
export interface SurveyAnswer {
  itemId: number
  problemId: number
  value: string
}

// SubmitAnswers 请求体（契约 §4.5；X-Client-Request-Id 走 header，不进 body）
export interface SubmitAnswersRequest {
  subjectId: number
  structVersion: number
  answers: SurveyAnswer[]
}

// 提交/结果响应（契约 §3.3 SurveyResult）
export interface SurveyResult {
  submitted: boolean
  totalScore: number
  levelCode: string
  levelName: string
  advice: string
  // 分流路由：good | doctor（服务端按 level.code 映射，兜底 good）
  nextRoute: string
  submittedAt: string
}

// 本地草稿（utils/survey.ts 用；key = survey:draft:{subjectId}）
// answers 键 = item.itemId，值 = 原生作答（未 JSON 编码）：
//   SINGLE=string | MULTIPLE=string[] | TEXT=string | COMPOSITE={fieldKey:value}
export interface SurveyDraft {
  structVersion: number
  currentIndex: number
  answers: Record<number, string | string[] | Record<string, string>>
}
