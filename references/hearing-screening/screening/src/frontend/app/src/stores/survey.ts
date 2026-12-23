// src/frontend/app/src/stores/survey.ts
// survey 模块会话状态：activityCode/subjectId/structVersion/草稿 等
// 持久化范式对齐 stores/user.ts（每个 setter 同步 uni.setStorageSync，初始化从 storage 反序列化）
import { defineStore } from 'pinia'
import { ref } from 'vue'
import type { SurveyResult, SurveyDraft } from '@/types/survey'
import type { SurveyRouteState } from '@/utils/router'
import { draftKey, isSubjectValidForActivity } from '@/utils/survey'

// 持久化键（草稿独立 key 按 subjectId 键化）
const K_ACTIVITY = 'survey:activityCode'
const K_SUBJECT_ID = 'survey:subjectId'
// 受试者所属活动码：subjectId 是「按活动」的，单独记住归属才能判定其对当前活动是否有效
const K_SUBJECT_ACT = 'survey:subjectActivityCode'
const K_SUBJECT_NO = 'survey:subjectNo'
const K_QID = 'survey:questionnaireId'
const K_HAS_QUE = 'survey:hasQuestionnaire'
const K_STRUCT_VER = 'survey:structVersion'
const K_CONSENTED = 'survey:consented'
const K_SUBMITTED = 'survey:submitted'
const K_NEXT_ROUTE = 'survey:nextRoute'
const K_PENDING_RID = 'survey:pendingClientRequestId'
// 扫活动码 JSON 携带的优惠券标识（仅识别记录，发券仍由 admin 端手动触发）
const K_PENDING_VC = 'survey:pendingCouponVc'

export const useSurveyStore = defineStore('survey', () => {
  // —— 会话状态（初始化从 storage 恢复，跨 login 重定向不丢）——
  const activityCode = ref<string>(uni.getStorageSync(K_ACTIVITY) || '')
  const subjectId = ref<number>(uni.getStorageSync(K_SUBJECT_ID) || 0)
  const subjectActivityCode = ref<string>(uni.getStorageSync(K_SUBJECT_ACT) || '')
  const subjectNo = ref<string>(uni.getStorageSync(K_SUBJECT_NO) || '')
  const questionnaireId = ref<number>(uni.getStorageSync(K_QID) || 0)
  // 本活动是否配置问卷（活动-问卷解耦，计划 203834）：false 时签到后跳过作答页
  const hasQuestionnaire = ref<boolean>(uni.getStorageSync(K_HAS_QUE) || false)
  const structVersion = ref<number>(uni.getStorageSync(K_STRUCT_VER) || 0)
  const consented = ref<boolean>(uni.getStorageSync(K_CONSENTED) || false)
  const submitted = ref<boolean>(uni.getStorageSync(K_SUBMITTED) || false)
  const nextRoute = ref<string>(uni.getStorageSync(K_NEXT_ROUTE) || '')
  // S7 提交会话 UUID（网络重试复用，新会话轮换）
  const pendingClientRequestId = ref<string>(uni.getStorageSync(K_PENDING_RID) || '')
  // 扫活动码 JSON 携带的优惠券标识（仅识别记录，发券仍由 admin 端手动触发）
  const pendingCouponVc = ref<string>(uni.getStorageSync(K_PENDING_VC) || '')
  // 结果缓存（内存，不入 storage；由 getResult/submitAnswers 填充）
  const result = ref<SurveyResult | null>(null)
  // 一次性入场标志（内存态，刻意不持久化——防陈旧标志把普通回首页误判为扫码入场）：
  // App onLaunch/onShow 解析到扫码活动码时置位，home.onShow 消费一次后清零。
  // 解决「扫码入场这一次要全量分流」与「onShow 反死循环（结果页完成→首页不弹回）」的矛盾
  const entryPending = ref(false)

  // —— setters（同步持久化）——
  // 切换活动时必须先作废上一场的受试者会话：subjectId/subjectNo/问卷快照/同意态
  // 都是「按活动」的，留着会让签到页凭旧 subjectId 直接进成功态（显示上一场的 HS 号），
  // 且随后用新活动的 questionnaireId 配旧 subjectId 去取题 → 服务端 412、作答页白屏。
  function setActivityCode(code: string) {
    if (code && code !== activityCode.value) {
      clearSubjectSession()
    }
    activityCode.value = code
    uni.setStorageSync(K_ACTIVITY, code)
  }

  // 当前活动是否已有有效受试者（归属活动一致才算数）。
  // 签到页据此判定「已签到」，而非只看 subjectId 非零——后者会让上一场的
  // HS 号显示在新活动的签到成功页，并把旧 subjectId 配新问卷 ID 发给服务端。
  function hasSubjectForCurrentActivity(): boolean {
    return isSubjectValidForActivity(subjectId.value, subjectActivityCode.value, activityCode.value)
  }

  // 清受试者维度会话（保留 activityCode 本身，由调用方随后写入新值）
  function clearSubjectSession() {
    clearDraft()
    clearPendingClientRequestId()
    const keys = [K_SUBJECT_ID, K_SUBJECT_ACT, K_SUBJECT_NO, K_QID, K_HAS_QUE, K_STRUCT_VER, K_CONSENTED, K_SUBMITTED, K_NEXT_ROUTE]
    keys.forEach((k) => uni.removeStorageSync(k))
    subjectActivityCode.value = ''
    subjectId.value = 0
    subjectNo.value = ''
    questionnaireId.value = 0
    hasQuestionnaire.value = false
    structVersion.value = 0
    consented.value = false
    submitted.value = false
    nextRoute.value = ''
    result.value = null
  }

  // CheckIn 返回值落地（subjectId/subjectNo/questionnaireId/hasQuestionnaire 同时设置）
  function setCheckIn(sid: number, sno: string, qid: number, hasQue: boolean) {
    subjectId.value = sid
    subjectNo.value = sno
    questionnaireId.value = qid
    hasQuestionnaire.value = hasQue
    // 记住该 subjectId 属于哪个活动，供 hasSubjectForCurrentActivity 判定
    subjectActivityCode.value = activityCode.value
    uni.setStorageSync(K_SUBJECT_ACT, activityCode.value)
    uni.setStorageSync(K_SUBJECT_ID, sid)
    uni.setStorageSync(K_SUBJECT_NO, sno)
    uni.setStorageSync(K_QID, qid)
    uni.setStorageSync(K_HAS_QUE, hasQue)
  }

  // 活动解析结果落地（resolveActivity 后调用；签到前即可确定有无问卷）
  function setHasQuestionnaire(v: boolean) {
    hasQuestionnaire.value = v
    uni.setStorageSync(K_HAS_QUE, v)
  }

  function setConsented(v: boolean) {
    consented.value = v
    uni.setStorageSync(K_CONSENTED, v)
  }

  // 快照落地 structVersion + questionnaireId（GetQuestionnaire 后调用）
  function setSnapshot(qid: number, ver: number) {
    questionnaireId.value = qid
    structVersion.value = ver
    uni.setStorageSync(K_QID, qid)
    uni.setStorageSync(K_STRUCT_VER, ver)
  }

  // 落提交态与分流去向（setResult / markSubmittedFromServer 共用，禁止两处各写同一批 key）
  function persistSubmitted(sub: boolean, route: string) {
    submitted.value = sub
    nextRoute.value = route
    uni.setStorageSync(K_SUBMITTED, sub)
    uni.setStorageSync(K_NEXT_ROUTE, route)
  }

  function setResult(r: SurveyResult) {
    result.value = r
    persistSubmitted(r.submitted, r.nextRoute)
  }

  // 服务端回告「答卷已提交」时落提交态（签到重入分流用，计划 942720）。
  // 注意：刻意不写 result 缓存——result-good 页见 result.submitted=true 会跳过 getResult 回填，
  // 伪造的空结果会让页面只剩兜底文案；真实结果由结果页自调 getResult 拉取
  function markSubmittedFromServer(route: string) {
    persistSubmitted(true, route)
  }

  // 组装 routeBySurveyState 入参的唯一口径（防调用方硬编码假状态重蹈覆辙）：
  // subjectId 经归属活动校验，跨活动残留视为未签到
  function routeState(loggedIn: boolean): SurveyRouteState {
    return {
      loggedIn,
      activityCode: activityCode.value,
      subjectId: hasSubjectForCurrentActivity() ? subjectId.value : 0,
      consented: consented.value,
      submitted: submitted.value,
      nextRoute: nextRoute.value,
      hasQuestionnaire: hasQuestionnaire.value,
    }
  }

  // 置位一次性入场标志（App onLaunch/onShow 解析到扫码活动码时调用）
  function markEntryPending() {
    entryPending.value = true
  }

  // 消费入场标志：读取即清零并返回旧值（仅扫码入场后的首次 home.onShow 分流生效）
  function consumeEntryPending(): boolean {
    const pending = entryPending.value
    entryPending.value = false
    return pending
  }

  // S7：提交会话 UUID（首次提交生成，网络重试复用，成功后清除）
  function setPendingClientRequestId(rid: string) {
    pendingClientRequestId.value = rid
    uni.setStorageSync(K_PENDING_RID, rid)
  }

  function clearPendingClientRequestId() {
    pendingClientRequestId.value = ''
    uni.removeStorageSync(K_PENDING_RID)
  }

  // 扫活动码携带的优惠券标识（仅持久化识别记录，发券由 admin 端手动；undefined 时清空）
  function setPendingCouponVc(vc?: string) {
    pendingCouponVc.value = vc || ''
    if (vc) {
      uni.setStorageSync(K_PENDING_VC, vc)
    } else {
      uni.removeStorageSync(K_PENDING_VC)
    }
  }

  // —— 草稿（key 按 subjectId 键化）——
  // 读草稿；无则 null
  function loadDraft(): SurveyDraft | null {
    // 未签到无 subjectId，不读草稿
    if (!subjectId.value) return null
    return uni.getStorageSync(draftKey(subjectId.value)) || null
  }

  // 写草稿（含 structVersion 锚定）
  function saveDraft(d: SurveyDraft) {
    // 未签到无 subjectId，不写草稿
    if (!subjectId.value) return
    uni.setStorageSync(draftKey(subjectId.value), d)
  }

  // 清当前 subjectId 的草稿（提交成功后调用）
  function clearDraft() {
    // 未签到无 subjectId，无草稿可清
    if (!subjectId.value) return
    uni.removeStorageSync(draftKey(subjectId.value))
  }

  // 流程结束/退出登录：清全部会话状态（含草稿与活动码）
  function reset() {
    // 受试者维度状态与切活动时清的是同一批，复用避免两处漏改
    clearSubjectSession()
    uni.removeStorageSync(K_ACTIVITY)
    activityCode.value = ''
    // 优惠券标识随活动一起清空
    setPendingCouponVc(undefined)
  }

  return {
    activityCode, subjectId, subjectActivityCode, subjectNo, questionnaireId, hasQuestionnaire, structVersion,
    consented, submitted, nextRoute, pendingClientRequestId, pendingCouponVc, result,
    hasSubjectForCurrentActivity,
    setActivityCode, setCheckIn, setConsented, setHasQuestionnaire, setSnapshot, setResult,
    markSubmittedFromServer, routeState, markEntryPending, consumeEntryPending,
    setPendingClientRequestId, clearPendingClientRequestId, setPendingCouponVc,
    loadDraft, saveDraft, clearDraft, reset,
  }
})
