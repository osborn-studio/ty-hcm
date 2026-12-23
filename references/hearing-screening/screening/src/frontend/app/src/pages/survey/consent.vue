<template>
  <view class="consent-page">
    <view class="consent-icon"><text class="consent-icon__emoji">📄</text></view>
    <text class="consent-title">用户授权与告知</text>
    <text class="consent-body">您好！为了更好地为您提供听力健康服务，我们需要征得您的同意。</text>

    <view class="consent-quote">
      <text class="consent-quote__text">"同意工作人员根据筛查结果进行健康回访及听力服务建议咨询回访？"</text>
    </view>
    <text class="consent-privacy">您的筛查数据将被加密保存，仅用于本次社区公益活动及后续必要的听力健康随访。（政策版本 {{ POLICY_VERSION }}）</text>

    <!-- 勾选行 -->
    <view class="consent-check" @tap="agreed = !agreed">
      <view class="checkbox" :class="{ 'checkbox--checked': agreed }">
        <text v-if="agreed" class="checkbox__mark">✓</text>
      </view>
      <text class="consent-check__text">
        我已阅读并同意
        <text class="consent-check__link" @tap.stop="goPolicy">《详细用户协议/隐私政策》</text>
      </text>
    </view>
    <!-- 未勾选错误提示（红字，默认隐藏） -->
    <text v-if="showErr" class="consent-err">请先阅读并勾选同意协议</text>

    <view class="consent-actions">
      <button
        class="consent-btn"
        :class="{ 'consent-btn--active': agreed, 'shake': shaking }"
        :disabled="submitting"
        @tap="handleContinue"
      >
        同意并继续
      </button>
      <text class="consent-decline" @tap="decline">暂不同意</text>
    </view>
  </view>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { consent } from '@/api/survey'
import { useSurveyStore } from '@/stores/survey'
import { POLICY_VERSION } from '@/utils/survey'
import { ROUTE, resultRoute } from '@/utils/router'

const surveyStore = useSurveyStore()
// 是否勾选同意
const agreed = ref(false)
// 错误提示显隐
const showErr = ref(false)
// 按钮抖动动画
const shaking = ref(false)
// 提交中（防重复）
const submitting = ref(false)

// 同意并继续
async function handleContinue() {
  // 未勾选 → 错误提示 + 按钮抖动（原型 translate-x 100ms）
  if (!agreed.value) {
    showErr.value = true
    shaking.value = true
    setTimeout(() => {
      shaking.value = false
    }, 100)
    return
  }
  // 已同意（幂等 no-op）直接分流
  if (surveyStore.consented) {
    uni.reLaunch({ url: consentedTarget() })
    return
  }
  // 调后端留痕（CQUE-03）
  submitting.value = true
  try {
    const res = await consent({
      subjectId: surveyStore.subjectId,
      agreed: true,
      policyVersion: POLICY_VERSION,
    })
    surveyStore.setConsented(true)
    // 一跳直达结果页：优先用服务端下发的权威去向（Consent.next=good/doctor），
    // 空值回退本地缓存的 nextRoute（防旧版后端仍返回 "survey" 等历史值）
    uni.reLaunch({ url: resultRoute(pickNextRoute(res?.next)) })
  } catch (err) {
    console.error('[consent] failed', err)
  } finally {
    submitting.value = false
  }
}

// 取权威去向：仅接受 good/doctor 两个合法值，其余（空/历史 "survey"）回退本地缓存
function pickNextRoute(serverNext?: string): string {
  // 服务端下发合法值优先（0001 起 Consent 返回答卷计分的真实去向）
  if (serverNext === 'good' || serverNext === 'doctor') return serverNext
  // 无问卷活动：无评分不做分流判定，统一走检测路径（owner 决策，计划 203834）
  if (!surveyStore.hasQuestionnaire) return 'doctor'
  return surveyStore.nextRoute
}

// 已同意态重入本页时的去向：无问卷直达检测室；有问卷已提交按 nextRoute；否则回首页
function consentedTarget(): string {
  if (!surveyStore.hasQuestionnaire) return ROUTE.RESULT_DOCTOR
  return surveyStore.submitted ? resultRoute(surveyStore.nextRoute) : ROUTE.HOME
}

// 跳政策全文
function goPolicy() {
  uni.navigateTo({ url: ROUTE.POLICY })
}

// 暂不同意 → 返回首页（终止流程，可重入）
function decline() {
  uni.reLaunch({ url: ROUTE.HOME })
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.consent-page {
  min-height: 100vh;
  background: #fff;
  padding: 48rpx;
}
.consent-icon {
  width: 128rpx;
  height: 128rpx;
  background: $orange-50;
  border-radius: 32rpx;
  display: flex;
  align-items: center;
  justify-content: center;
  margin-bottom: 32rpx;
}
.consent-icon__emoji {
  font-size: 64rpx;
}
.consent-title {
  display: block;
  font-size: 44rpx;
  font-weight: bold;
  color: #111827;
  margin-bottom: 24rpx;
}
.consent-body {
  display: block;
  font-size: 30rpx;
  color: #4b5563;
  line-height: 1.7;
  margin-bottom: 32rpx;
}
.consent-quote {
  background: #f9fafb;
  border: 1rpx solid #f3f4f6;
  border-radius: 24rpx;
  padding: 40rpx;
  margin-bottom: 24rpx;
}
.consent-quote__text {
  font-size: 28rpx;
  color: #6b7280;
  font-style: italic;
  line-height: 1.7;
}
.consent-privacy {
  display: block;
  font-size: 26rpx;
  color: #9ca3af;
  line-height: 1.7;
  margin-bottom: 64rpx;
}

/* 勾选行 */
.consent-check {
  display: flex;
  align-items: flex-start;
  gap: 16rpx;
  margin-bottom: 16rpx;
}
.checkbox {
  width: 44rpx;
  height: 44rpx;
  border: 4rpx solid #d1d5db;
  border-radius: 12rpx;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
}
.checkbox--checked {
  background: $orange-primary;
  border-color: $orange-primary;
}
.checkbox__mark {
  color: #fff;
  font-size: 28rpx;
  font-weight: bold;
}
.consent-check__text {
  font-size: 28rpx;
  color: #4b5563;
  line-height: 1.6;
}
.consent-check__link {
  color: $orange-primary;
  font-weight: bold;
  text-decoration: underline;
}
.consent-err {
  display: block;
  font-size: 24rpx;
  color: #ef4444;
  margin-bottom: 32rpx;
}

/* 底部操作区 */
.consent-actions {
  margin-top: auto;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 24rpx;
}
.consent-btn {
  width: 100%;
  padding: 32rpx 0;
  border-radius: 24rpx;
  font-size: 34rpx;
  font-weight: 500;
  @include disabled-btn;
}
.consent-btn::after {
  border: none;
}
.consent-btn--active {
  @include orange-primary-btn;
}
.consent-decline {
  font-size: 28rpx;
  color: #9ca3af;
}

/* 抖动动画（原型 100ms translate-x） */
.shake {
  animation: shake 0.1s;
}
@keyframes shake {
  0% {
    transform: translateX(0);
  }
  50% {
    transform: translateX(8rpx);
  }
  100% {
    transform: translateX(0);
  }
}
</style>
