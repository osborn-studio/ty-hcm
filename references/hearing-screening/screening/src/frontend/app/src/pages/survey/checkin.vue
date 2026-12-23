<template>
  <view class="checkin-page">
    <!-- 未签到态：活动识别 -->
    <view v-if="!checkedIn" class="checkin-info">
      <view class="info-card">
        <text class="info-card__title">{{ activity?.activityName || '活动加载中...' }}</text>
        <view class="info-row">
          <text class="info-row__label">活动地点</text>
          <text class="info-row__value">{{ activity?.location || '-' }}</text>
        </view>
        <view class="info-row">
          <text class="info-row__label">问卷</text>
          <!-- 活动可不配置问卷：此时明确告知无需填写，避免用户以为漏加载 -->
          <text class="info-row__value">
            {{ activity && !activity.hasQuestionnaire ? '本活动无需填写问卷' : (activity?.questionnaireName || '-') }}
          </text>
        </view>
        <view class="info-row">
          <text class="info-row__label">活动编码</text>
          <text class="info-row__value">{{ surveyStore.activityCode }}</text>
        </view>
      </view>
      <view class="info-note">
        <text class="info-note__text">请确认活动信息后点击下方按钮完成签到。</text>
      </view>
      <!-- 签到按钮（loading 态防重复点击） -->
      <button class="checkin-btn" :disabled="loading" @tap="handleCheckIn">
        {{ loading ? '签到中...' : '扫码签到' }}
      </button>
    </view>

    <!-- 签到成功态：HS 号橙色虚线卡片（原型 checkin.html） -->
    <view v-else class="checkin-success">
      <view class="success-icon"><text class="success-icon__mark">✓</text></view>
      <text class="success-title">签到成功</text>
      <text class="success-subtitle">欢迎参加本次听力健康筛查</text>
      <view class="hs-card">
        <text class="hs-card__label">受试者唯一ID</text>
        <!-- 服务端 checkIn 返回的 subjectNo（禁前端随机，AC-02） -->
        <text class="hs-card__id">{{ surveyStore.subjectNo }}</text>
      </view>
      <view class="info-note">
        <text class="info-note__text">该ID将用于后续检查流程的识别，请勿关闭小程序或退出当前页面。</text>
      </view>
      <button class="checkin-btn" @tap="goSurvey">确认签到</button>
    </view>
  </view>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { onLoad } from '@dcloudio/uni-app'
import { resolveActivity, checkIn } from '@/api/survey'
import { useSurveyStore } from '@/stores/survey'
import { reLaunchWithRetry, ROUTE, routeBySurveyState } from '@/utils/router'
import type { ActivityInfo } from '@/types/survey'

// 「流程已走完」的分流终点集合：onLoad/签到响应命中即直接跳走，不再渲染签到 UI
const COMPLETED_TARGETS: string[] = [ROUTE.CONSENT, ROUTE.RESULT_GOOD, ROUTE.RESULT_DOCTOR]

const surveyStore = useSurveyStore()
// 活动上下文（resolveActivity 返回）
const activity = ref<ActivityInfo | null>(null)
const loading = ref(false)
// 是否已签到（控制成功态/识别态切换）
const checkedIn = ref(false)

onLoad(async () => {
  // 校验入场凭证：无 activityCode 提示并回首页
  if (!surveyStore.activityCode) {
    uni.showToast({ title: '未识别到活动码，请重新扫码', icon: 'none' })
    setTimeout(() => uni.reLaunch({ url: ROUTE.HOME }), 1500)
    return
  }
  // 已完成短路（计划 942720 断点③）：本地状态已知该去同意页/结果页 → 直接走人，
  // 不渲染签到 UI、不发 resolveActivity（防闪屏）；SURVEY/CHECKIN 目标则继续既有流程
  // （重进签到页查看 HS 号是合法场景，不强跳作答页）
  const target = routeBySurveyState(surveyStore.routeState(true))
  if (target && COMPLETED_TARGETS.includes(target)) {
    // 刚 navigateTo 进本页又立即改道，导航窗口内 reLaunch 需走重试收口防白屏（942720 加固）
    reLaunchWithRetry(target)
    return
  }
  // 已有「本活动」的 subjectId（重复进入/续答）→ 直接进成功态（幂等签到不重复建号）。
  // 必须校验归属活动：只看 subjectId 非零会让扫另一个活动码时沿用上一场的受试者，
  // 页面显示旧 HS 号且后续用新问卷 ID 配旧 subjectId 取题 → 服务端 412、作答页白屏。
  if (surveyStore.hasSubjectForCurrentActivity()) {
    checkedIn.value = true
  }
  await loadActivity()
})

// 拉取活动上下文（CQUE-01）
async function loadActivity() {
  try {
    // resolveActivity 成功裸 JSON 直返 ActivityInfo
    const res = await resolveActivity(surveyStore.activityCode)
    activity.value = res
    // 缓存活动绑定的 questionnaireId（structVersion 保持现状，GetQuestionnaire 后再落真实版本）
    if (res?.questionnaireId) {
      surveyStore.setSnapshot(res.questionnaireId, surveyStore.structVersion)
    }
    // 缓存有无问卷（签到前即可确定，供签到成功后分流；服务端权威字段）
    surveyStore.setHasQuestionnaire(!!res?.hasQuestionnaire)
  } catch (err) {
    // 活动不存在/已结束(404)、问卷未发布(412) 等 —— request.ts 已 toast message
    console.error('[checkin] resolveActivity failed', err)
  }
}

// 签到（CQUE-02，幂等）
async function handleCheckIn() {
  loading.value = true
  try {
    // checkIn 成功裸 JSON 直返 CheckInResponse
    const res = await checkIn(surveyStore.activityCode)
    // 缓存 subjectId（全链透传）+ subjectNo + questionnaireId + 有无问卷
    surveyStore.setCheckIn(res.subjectId, res.subjectNo, res.questionnaireId, !!res.hasQuestionnaire)
    // 服务端回告的同意留痕落地（consent_at 权威值；storage 丢失/换设备场景恢复会话）
    surveyStore.setConsented(!!res.consented)
    // 已提交过答卷（幂等命中老受试者）：跳过签到成功态，直接按 consented/nextRoute 分流
    // ——这是「清缓存/换设备重扫已完成活动」的主通道（计划 942720 断点③）
    if (res.answered) {
      surveyStore.markSubmittedFromServer(res.nextRoute || '')
      uni.showToast({ title: '您已完成本次筛查', icon: 'none' })
      const target = routeBySurveyState(surveyStore.routeState(true))
      if (target) {
        reLaunchWithRetry(target)
      }
      return
    }
    checkedIn.value = true
  } catch (err) {
    console.error('[checkin] checkIn failed', err)
  } finally {
    loading.value = false
  }
}

// 签到成功后的下一步：按真实会话状态分流——有问卷进作答页；无问卷未同意进知情同意、
// 已同意直达检测室；已提交走结果链（覆盖并修正原「hasQuestionnaire 三元」的手写分流）
function goSurvey() {
  const target = routeBySurveyState(surveyStore.routeState(true)) || ROUTE.SURVEY
  // 作答/同意页保留页面栈允许返回；结果页为流程终态用 reLaunch 收栈（重试收口防白屏）
  if (target === ROUTE.SURVEY || target === ROUTE.CONSENT) {
    uni.navigateTo({ url: target })
  } else {
    reLaunchWithRetry(target)
  }
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.checkin-page {
  min-height: 100vh;
  background: #f9fafb;
  padding: 32rpx;
}

/* 通用卡片 */
.info-card,
.hs-card {
  background: #fff;
  border-radius: 32rpx;
  padding: 40rpx;
  box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.05);
  margin-bottom: 24rpx;
}
.info-card__title {
  display: block;
  font-size: 36rpx;
  font-weight: bold;
  color: #111827;
  margin-bottom: 24rpx;
}
.info-row {
  display: flex;
  justify-content: space-between;
  padding: 16rpx 0;
  border-bottom: 1rpx solid #f3f4f6;
}
.info-row:last-child {
  border: none;
}
.info-row__label {
  font-size: 28rpx;
  color: #6b7280;
}
.info-row__value {
  font-size: 28rpx;
  color: #111827;
  font-weight: 500;
}

/* 提示框 */
.info-note {
  background: #f9fafb;
  border-radius: 24rpx;
  padding: 24rpx;
  margin-bottom: 32rpx;
}
.info-note__text {
  font-size: 26rpx;
  color: #6b7280;
  line-height: 1.6;
}

/* 签到成功态 */
.checkin-success {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding-top: 64rpx;
}
.success-icon {
  width: 128rpx;
  height: 128rpx;
  border-radius: 50%;
  background: #ecfdf5;
  display: flex;
  align-items: center;
  justify-content: center;
  margin-bottom: 32rpx;
}
.success-icon__mark {
  font-size: 72rpx;
  color: #16a34a;
  font-weight: bold;
}
.success-title {
  font-size: 44rpx;
  font-weight: bold;
  color: #111827;
  margin-bottom: 12rpx;
}
.success-subtitle {
  font-size: 28rpx;
  color: #6b7280;
  margin-bottom: 48rpx;
}

/* HS 号橙色虚线卡片（原型核心样式） */
.hs-card {
  @include orange-dashed-card;
  text-align: center;
  width: 100%;
  box-sizing: border-box;
}
.hs-card__label {
  display: block;
  font-size: 24rpx;
  color: $orange-primary;
  letter-spacing: 4rpx;
  margin-bottom: 16rpx;
}
.hs-card__id {
  display: block;
  font-size: 64rpx;
  font-weight: 900;
  color: $orange-primary;
  letter-spacing: 4rpx;
}

/* 主按钮（橙色渐变） */
.checkin-btn {
  @include orange-primary-btn;
  width: 100%;
  padding: 32rpx 0;
  font-size: 34rpx;
  margin-top: 16rpx;
}
.checkin-btn::after {
  border: none;
}
.checkin-btn[disabled] {
  @include disabled-btn;
}
</style>
