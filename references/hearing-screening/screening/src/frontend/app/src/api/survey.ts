// src/frontend/app/src/api/survey.ts
// C 端问卷子域 6 端点封装（契约 docs/modules/que-c-mini-api-and-sequence.md §4）
// 路径相对 BASE_URL（已含 /api/v1）；成功响应裸 JSON，request.ts fallthrough resolve 原始 data
import request from '@/utils/request'
import type {
  ActivityInfo,
  CheckInResponse,
  ConsentRequest,
  ConsentResponse,
  SubmitAnswersRequest,
  SurveyQuestionnaireSnapshot,
  SurveyResult,
} from '@/types/survey'

// CQUE-01 扫码入场与活动识别（契约 §4.1）
export function resolveActivity(activityCode: string) {
  return request<ActivityInfo>({
    url: `/survey/activities/${activityCode}`,
    method: 'GET',
  })
}

// CQUE-02 签到（幂等，契约 §4.2；body 字段仅 activityCode 已由 path 提供，发空对象）
export function checkIn(activityCode: string) {
  return request<CheckInResponse>({
    url: `/survey/activities/${activityCode}/check-in`,
    method: 'POST',
    data: {},
  })
}

// CQUE-03 知情同意（幂等，契约 §4.3）
export function consent(payload: ConsentRequest) {
  return request<ConsentResponse>({
    url: '/survey/consent',
    method: 'POST',
    data: payload,
  })
}

// CQUE-04 拉取已发布问卷快照（脱敏，契约 §4.4；query subjectId 为 camelCase）
export function getQuestionnaire(questionnaireId: number, subjectId: number) {
  return request<SurveyQuestionnaireSnapshot>({
    url: `/survey/questionnaires/${questionnaireId}?subjectId=${subjectId}`,
    method: 'GET',
  })
}

// CQUE-06 提交答卷（核心，幂等，契约 §4.5）
// clientRequestId = UUID v4，由调用方现生成（utils/survey.ts genClientRequestId）；
// 同一提交会话的网络重试必须复用同一 clientRequestId（S7），新会话换新 UUID
export function submitAnswers(
  questionnaireId: number,
  payload: SubmitAnswersRequest,
  clientRequestId: string,
) {
  return request<SurveyResult>({
    url: `/survey/questionnaires/${questionnaireId}/answers`,
    method: 'POST',
    data: payload,
    // 幂等头（契约 §2.2）：服务端以此 header 为权威幂等键
    header: { 'X-Client-Request-Id': clientRequestId },
  })
}

// CQUE-08 结果查询（重复提交拦截，契约 §4.6；未提交返回 submitted=false）
export function getResult(subjectId: number) {
  return request<SurveyResult>({
    url: `/survey/subjects/${subjectId}/result`,
    method: 'GET',
  })
}
