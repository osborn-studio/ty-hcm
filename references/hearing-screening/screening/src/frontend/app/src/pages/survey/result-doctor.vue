<!-- src/frontend/app/src/pages/survey/result-doctor.vue -->
<!-- CQUE-07 检测室引导页（nextRoute=doctor）。HS 号二维码 canvas，失败降级文本 -->
<template>
  <view class="doctor-page">
    <view class="doctor-guide"><text class="doctor-guide__emoji">🩺</text></view>
    <text class="doctor-title">请移步至听力检测室</text>
    <text class="doctor-desc">接下来将由专业医生为您进行听力筛查测试，请向医生出示您的二维码</text>

    <!-- QR 卡片：绘制期间保持 canvas 挂载；最终失败才降级为 HS 号文本 -->
    <view class="qr-card">
      <!-- 微信小程序 canvas 1d 绘制，不使用 DOM 或 type=2d -->
      <canvas
        v-if="qrState !== 'failed'"
        canvas-id="qrCanvas"
        id="qrCanvas"
        class="qr-canvas"
      ></canvas>
      <view v-else class="qr-fallback"><text class="qr-fallback__id">{{ surveyStore.subjectNo }}</text></view>
      <text class="qr-label">受试者 ID</text>
      <text class="qr-id">{{ surveyStore.subjectNo }}</text>
      <view class="qr-pill"><text>请向医生出示此码</text></view>
    </view>

    <view class="doctor-tip">
      <text class="doctor-tip__h">温馨提示</text>
      <text class="doctor-tip__item">• 听力检测大约需要 10-15 分钟</text>
      <text class="doctor-tip__item">• 检测过程中如有任何不适请及时告知医生</text>
      <text class="doctor-tip__item">• 请保持安静，配合医生的指令进行操作</text>
    </view>

    <button class="doctor-btn" @tap="goVerification">完成听力测试</button>
  </view>
</template>

<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { onReady } from '@dcloudio/uni-app'
import { useSurveyStore } from '@/stores/survey'
import { ROUTE } from '@/utils/router'
import { drawCanvasQr } from '@/utils/qrcode'

/** 问卷会话状态。 */
const surveyStore = useSurveyStore()
/** 二维码绘制状态：绘制中和成功态均保留 canvas 节点。 */
const qrState = ref<'drawing' | 'ready' | 'failed'>('drawing')
/** context 暂未就绪时的最大绘制次数。 */
const maxQrAttempts = 2
/** 两次绘制尝试之间的等待时间。 */
const qrRetryDelayMs = 50

onReady(async () => {
  // 等待 Vue 更新和微信小程序 canvas 节点同时完成挂载
  await nextTick()
  await drawQrWithRetry()
})

/** 等待指定毫秒数后继续有限重试。 */
function wait(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms))
}

/** 绘制受试者二维码，context 短暂不可用时仅重试一次。 */
async function drawQrWithRetry(attempt = 1): Promise<void> {
  // 二维码载荷必须保持为纯受试者编号，供医生端 ResolveBySubjectNo 使用
  const result = drawCanvasQr({
    canvasId: 'qrCanvas',
    text: surveyStore.subjectNo,
    width: 160,
    height: 160,
  })
  if (result.ok) {
    qrState.value = 'ready'
    return
  }
  // 空编号无法通过重试恢复；其他绘制失败允许等待节点稳定后再试一次
  if (result.reason !== 'EMPTY_TEXT' && attempt < maxQrAttempts) {
    await wait(qrRetryDelayMs)
    return drawQrWithRetry(attempt + 1)
  }
  console.error('[result-doctor] 二维码最终绘制失败', { reason: result.reason, attempt })
  qrState.value = 'failed'
}

/** 完成听力测试后进入核销凭证页面。 */
function goVerification() {
  uni.navigateTo({ url: ROUTE.VERIFICATION })
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.doctor-page {
  min-height: 100vh;
  background: #fff;
  padding: 64rpx 32rpx;
  display: flex;
  flex-direction: column;
  align-items: center;
}
.doctor-guide {
  width: 144rpx;
  height: 144rpx;
  border-radius: 50%;
  background: $orange-50;
  display: flex;
  align-items: center;
  justify-content: center;
  margin-bottom: 32rpx;
}
.doctor-guide__emoji {
  font-size: 72rpx;
}
.doctor-title {
  font-size: 44rpx;
  font-weight: bold;
  color: #111827;
  margin-bottom: 16rpx;
}
.doctor-desc {
  font-size: 28rpx;
  color: #6b7280;
  line-height: 1.6;
  margin-bottom: 48rpx;
  text-align: center;
}
.qr-card {
  width: 100%;
  background: #fff;
  border-radius: 32rpx;
  padding: 48rpx;
  box-shadow: 0 4rpx 24rpx rgba(255, 107, 53, 0.1);
  display: flex;
  flex-direction: column;
  align-items: center;
  margin-bottom: 32rpx;
}
.qr-canvas {
  width: 320rpx;
  height: 320rpx;
}
.qr-fallback {
  width: 320rpx;
  height: 320rpx;
  border: 2rpx dashed $orange-200;
  border-radius: 24rpx;
  display: flex;
  align-items: center;
  justify-content: center;
}
.qr-fallback__id {
  font-size: 40rpx;
  font-weight: bold;
  color: $orange-primary;
}
.qr-label {
  font-size: 22rpx;
  color: #9ca3af;
  letter-spacing: 4rpx;
  margin-top: 24rpx;
}
.qr-id {
  font-size: 40rpx;
  font-weight: bold;
  color: #111827;
  letter-spacing: 4rpx;
  margin-top: 8rpx;
}
.qr-pill {
  background: $orange-50;
  color: $orange-primary;
  font-size: 24rpx;
  padding: 12rpx 32rpx;
  border-radius: 999rpx;
  margin-top: 16rpx;
}
.doctor-tip {
  width: 100%;
  background: #eff6ff;
  border: 1rpx solid #dbeafe;
  border-radius: 20rpx;
  padding: 32rpx;
  margin-bottom: 48rpx;
}
.doctor-tip__h {
  display: block;
  font-size: 28rpx;
  font-weight: bold;
  color: #1d4ed8;
  margin-bottom: 12rpx;
}
.doctor-tip__item {
  display: block;
  font-size: 26rpx;
  color: #1e40af;
  line-height: 1.8;
}
.doctor-btn {
  @include orange-primary-btn;
  width: 100%;
  padding: 32rpx 0;
  font-size: 34rpx;
}
.doctor-btn::after {
  border: none;
}
</style>
