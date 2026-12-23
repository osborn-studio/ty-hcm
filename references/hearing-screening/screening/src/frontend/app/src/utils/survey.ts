// src/frontend/app/src/utils/survey.ts
// survey 模块纯逻辑（无 uni.* 依赖，可单测）
import type { QuestionType, SurveyItem, SurveyOption, SurveyItemConfig, CompositeField } from '@/types/survey'

// 隐私政策版本（契约 §4.3 正则 ^v\d+\.\d+(-\d{8})?$；本期锁定 v1.0）
export const POLICY_VERSION = 'v1.0'

// 生成 UUID v4 作为 X-Client-Request-Id 幂等键（契约 §2.2）
// mp-weixin 无 crypto.randomUUID，用手写 RFC4122 v4（Math.random 强度足够：客户端幂等键，服务端仅校验格式）
export function genClientRequestId(): string {
  // 模板占位 x 替换为随机 hex，y 位限定 8/9/a/b（v4 variant）
  const tpl = 'xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'
  return tpl.replace(/[xy]/g, (c) => {
    const r = (Math.random() * 16) | 0
    // y 位取 8/9/a/b
    const v = c === 'x' ? r : (r & 0x3) | 0x8
    return v.toString(16)
  })
}

// 解析 item.options JSON 字符串为选项数组（脱敏，仅 label/value）
export function parseItemOptions(item: SurveyItem): SurveyOption[] {
  // 空或非法兜底空数组，避免渲染崩溃
  if (!item.options) return []
  try {
    const parsed = JSON.parse(item.options)
    return Array.isArray(parsed) ? parsed : []
  } catch {
    return []
  }
}

// 解析 item.config JSON 字符串为 UI 配置（scoring 段已被后端剥离）
export function parseItemConfig(item: SurveyItem): SurveyItemConfig {
  if (!item.config) return {}
  try {
    return JSON.parse(item.config) as SurveyItemConfig
  } catch {
    return {}
  }
}

// 按题型把原生作答编码为 SurveyAnswer.value（契约 §3.3）
// SINGLE=string / MULTIPLE=string[] / TEXT=string / COMPOSITE={fieldKey:value} map
export function encodeAnswer(
  questionType: QuestionType,
  nativeValue: string | string[] | Record<string, string>,
): string {
  // questionType 当前仅用于语义标注，所有题型统一 JSON.stringify（契约 §3.3）
  return JSON.stringify(nativeValue)
}

// 草稿存储 key（按 subjectId 键化，防 S6 多活动同问卷串台，PRD §4.5 B3）
export function draftKey(subjectId: number): string {
  return `survey:draft:${subjectId}`
}

// COMPOSITE 字段是否可见（config.fields[] 无 visibleWhen 元数据，本期默认全可见，PRD F8）
// answers 参数预留给未来 QUE 补 visibleWhen 后的条件渲染
export function isCompositeFieldVisible(_field: CompositeField, _answers: Record<string, string>): boolean {
  // 本期无条件隐藏逻辑，渲染即必填
  return true
}

// 已缓存的受试者对当前活动是否有效（活动-受试者归属校验，计划 203834 任务 0015）。
//
// subjectId 是「按活动」的：同一微信用户扫另一个活动码会得到另一条受试记录。
// 只看 subjectId 非零会让签到页沿用上一场的受试者——页面显示上一场的 HS 号，
// 且后续拿新活动的 questionnaireId 配旧 subjectId 去取题，服务端 412、作答页白屏。
export function isSubjectValidForActivity(
  subjectId: number,
  subjectActivityCode: string,
  activityCode: string,
): boolean {
  // 三者缺一即视为无效（未签到 / 归属未知 / 无当前活动）
  if (!subjectId || !subjectActivityCode || !activityCode) return false
  return subjectActivityCode === activityCode
}
