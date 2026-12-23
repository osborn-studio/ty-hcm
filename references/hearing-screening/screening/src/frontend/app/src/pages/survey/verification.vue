<!-- src/frontend/app/src/pages/survey/verification.vue -->
<!-- 核销码展示页：接入 GetMyVerifyCode API，展示核销码二维码 -->
<template>
  <view class="verify-page">
    <view class="verify-badge"><text class="verify-badge__mark">🔑</text></view>
    <text class="verify-h">我的核销码</text>

    <!-- 加载态 -->
    <view v-if="loading" class="verify-card">
      <view class="verify-card__loading">
        <text class="verify-card__loading-text">加载中...</text>
      </view>
    </view>

    <!-- 无预约 / 未到店 状态 -->
    <view v-else-if="!verifyCode || verifyCode.verifyCodeStatus === 'NONE' || !verifyCode.hasArrivedAtStore" class="verify-card">
      <view class="verify-card__stripe"></view>
      <text class="verify-card__label">核销凭证</text>
      <view class="verify-card__placeholder">
        <text class="verify-card__placeholder-icon">{{ verifyCode?.verifyCodeStatus === 'NONE' ? '📅' : '📍' }}</text>
        <text class="verify-card__placeholder-text">
          {{ verifyCode?.verifyCodeStatus === 'NONE' ? '暂无核销码' : '请先扫描门店二维码' }}
        </text>
        <text class="verify-card__placeholder-hint">
          {{ verifyCode?.verifyCodeStatus === 'NONE'
            ? '完成听力筛查后，工作人员会电话回访为您预约门店检测'
            : '请使用首页"扫码"按钮扫描门店二维码到店后，核销码将自动显示' }}
        </text>
      </view>
    </view>

    <!-- 有核销码状态 -->
    <view v-else class="verify-card">
      <view class="verify-card__stripe"></view>
      <text class="verify-card__label">核销凭证</text>

      <!-- 核销码二维码（本地生成：内容=核销码 8 位纯数字，与后端 renderVerifyPng 一致） -->
      <view class="verify-card__qrcode">
        <canvas
          v-if="verifyCode.verifyCode"
          canvas-id="verifyQrCanvas"
          class="verify-card__qrcode-canvas"
        ></canvas>
      </view>

      <!-- 核销码明文 -->
      <view v-if="verifyCode.verifyCode" class="verify-card__code">
        <text class="verify-card__code-text">{{ formatVerifyCode(verifyCode.verifyCode) }}</text>
      </view>

      <view class="verify-card__divider"></view>

      <!-- 核销状态 -->
      <view class="verify-row">
        <text class="verify-row__label">核销状态</text>
        <text :class="['verify-row__value', `verify-row__value--${verifyCode.verifyCodeStatus?.toLowerCase()}`]">
          {{ getStatusText(verifyCode.verifyCodeStatus) }}
        </text>
      </view>

      <!-- 受试者ID -->
      <view v-if="surveyStore.subjectNo" class="verify-row">
        <text class="verify-row__label">受试者ID</text>
        <text class="verify-row__value">{{ surveyStore.subjectNo }}</text>
      </view>
    </view>

    <!-- 温馨提示 -->
    <view class="verify-tip">
      <text class="verify-tip__h">温馨提示</text>
      <text class="verify-tip__item">• 到店时请向工作人员出示此核销码</text>
      <text class="verify-tip__item">• 核销码仅限本人使用，不可转让</text>
      <text class="verify-tip__item">• 如有疑问请联系社区工作人员</text>
    </view>

    <button class="verify-btn verify-btn--outline" @tap="goHome">返回首页</button>
  </view>
</template>

<script setup lang="ts">
import { ref, onMounted, nextTick } from 'vue'
import { onReady } from '@dcloudio/uni-app'
import { useSurveyStore } from '@/stores/survey'
import { ROUTE } from '@/utils/router'
import { fetchMyVerifyCode } from '@/api/followup'
import { drawTextQrToCanvas, formatVerifyCode } from '@/utils/qrcode'
import type { MyVerifyCode } from '@/types/followup'

const surveyStore = useSurveyStore()
const loading = ref(true)
const verifyCode = ref<MyVerifyCode | null>(null)

onMounted(() => {
  // 数据拉取放在 onMounted；canvas 绘制延迟到 onReady（小程序页面首帧渲染完成，canvas DOM 才可靠可用）
  loading.value = true
  fetchMyVerifyCode()
    .then((res) => {
      verifyCode.value = res
    })
    .catch((err) => {
      console.error('加载核销码失败:', err)
      uni.showToast({ title: '加载失败', icon: 'none' })
    })
    .finally(() => {
      loading.value = false
    })
})

// onReady 在小程序首帧渲染完成后触发，此时 canvas 节点已挂载，绘制时序最可靠（对齐 coupon-detail.vue 范式）
onReady(async () => {
  // 等数据拉到 + v-if 把 canvas 插入 DOM
  await nextTick()
  const code = verifyCode.value?.verifyCode
  if (!code) return
  // 再等 100ms 让微信小程序原生层完成 canvas 布局，避免 drawQrcode 时画布尺寸为 0（修复扫码"未能识别"）
  await new Promise((r) => setTimeout(r, 100))
  // 核销码二维码内容 = 8 位纯数字 verifyCode（与后端 renderVerifyPng 一致，不走 JSON 包装）
  // size=210 与 CSS 420rpx 严格匹配（375 标准屏 420rpx=210px），与 coupon-detail.vue 对齐
  const ok = drawTextQrToCanvas('verifyQrCanvas', code, 210)
  if (!ok) {
    console.error('核销码二维码绘制失败，请重试')
  }
})

// drawQrImageToCanvas / formatVerifyCode 已抽至 @/utils/qrcode（与 coupon-list 共用，DRY）

/**
 * 获取核销状态文本
 */
function getStatusText(status?: string): string {
  const statusMap: Record<string, string> = {
    NONE: '未预约',
    ACTIVE: '有效',
    INACTIVE: '已失效',
    VERIFIED: '已核销',
  }
  return statusMap[status || ''] || '未知'
}

function goHome() {
  surveyStore.reset()
  uni.reLaunch({ url: ROUTE.HOME })
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.verify-page {
  min-height: 100vh;
  background: #f9fafb;
  padding: 48rpx 32rpx;
  display: flex;
  flex-direction: column;
  align-items: center;
}
.verify-badge {
  width: 112rpx;
  height: 112rpx;
  border-radius: 50%;
  background: #fff7ed;
  display: flex;
  align-items: center;
  justify-content: center;
  margin-bottom: 24rpx;
}
.verify-badge__mark {
  font-size: 56rpx;
}
.verify-h {
  font-size: 40rpx;
  font-weight: bold;
  color: #111827;
  margin-bottom: 40rpx;
}
.verify-card {
  width: 100%;
  background: #fff;
  border-radius: 32rpx;
  padding: 48rpx;
  position: relative;
  overflow: hidden;
  box-shadow: 0 2rpx 12rpx rgba(0, 0, 0, 0.06);
  margin-bottom: 32rpx;
}
.verify-card__stripe {
  position: absolute;
  top: 0;
  left: 0;
  width: 100%;
  height: 6rpx;
  background: $orange-primary;
}
.verify-card__label {
  display: block;
  font-size: 24rpx;
  color: #9ca3af;
  text-align: center;
  margin-bottom: 32rpx;
}
.verify-card__loading {
  padding: 80rpx 0;
  text-align: center;
}
.verify-card__loading-text {
  font-size: 28rpx;
  color: #9ca3af;
}
.verify-card__placeholder {
  margin: 32rpx 0;
  padding: 48rpx;
  background: $orange-50;
  border-radius: 20rpx;
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
}
.verify-card__placeholder-icon {
  font-size: 64rpx;
  margin-bottom: 16rpx;
}
.verify-card__placeholder-text {
  font-size: 32rpx;
  color: $orange-primary;
  font-weight: bold;
  margin-bottom: 12rpx;
}
.verify-card__placeholder-hint {
  font-size: 24rpx;
  color: #6b7280;
  line-height: 1.6;
}
.verify-card__qrcode {
  margin: 32rpx 0;
  display: flex;
  justify-content: center;
}
.verify-card__qrcode-canvas {
  /* 与 weapp-qrcode 绘制尺寸 210×210px 对齐（375 标准屏 420rpx=210px），尺寸过小会导致扫码解码失败 */
  width: 420rpx;
  height: 420rpx;
}
.verify-card__qrcode-image {
  width: 420rpx;
  height: 420rpx;
}
.verify-card__code {
  text-align: center;
  margin-top: 24rpx;
}
.verify-card__code-text {
  font-size: 36rpx;
  color: #111827;
  font-weight: bold;
  letter-spacing: 4rpx;
}
.verify-card__divider {
  border-top: 2rpx dashed #f3f4f6;
  margin: 32rpx 0;
}
.verify-row {
  display: flex;
  justify-content: space-between;
  padding: 16rpx 0;
}
.verify-row__label {
  font-size: 28rpx;
  color: #6b7280;
}
.verify-row__value {
  font-size: 28rpx;
  color: #111827;
  font-weight: 500;
}
.verify-row__value--active {
  color: #16a34a;
}
.verify-row__value--inactive {
  color: #9ca3af;
}
.verify-row__value--verified {
  color: #1d4ed8;
}
.verify-row__value--none {
  color: #9ca3af;
}
.verify-tip {
  width: 100%;
  background: #eff6ff;
  border-radius: 20rpx;
  padding: 32rpx;
  margin-bottom: 48rpx;
}
.verify-tip__h {
  display: block;
  font-size: 28rpx;
  font-weight: bold;
  color: #1d4ed8;
  margin-bottom: 12rpx;
}
.verify-tip__item {
  display: block;
  font-size: 26rpx;
  color: #1e40af;
  line-height: 1.8;
}
.verify-btn {
  width: 100%;
  padding: 28rpx 0;
  border-radius: 24rpx;
  font-size: 32rpx;
}
.verify-btn::after {
  border: none;
}
.verify-btn--outline {
  background: #fff;
  color: $orange-primary;
  border: 2rpx solid $orange-200;
}
</style>
