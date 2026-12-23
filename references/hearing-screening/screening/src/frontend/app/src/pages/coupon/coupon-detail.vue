<!-- src/frontend/app/src/pages/coupon/coupon-detail.vue -->
<!-- 优惠券详情页：展示券信息 + 二维码（仅 ISSUED 出示可扫码，CV-R27） -->
<template>
  <view class="coupon-detail-page">
    <!-- 加载中 -->
    <view v-if="loading" class="detail-loading">
      <text class="detail-loading__text">加载中...</text>
    </view>

    <!-- 参数错误 -->
    <view v-else-if="!coupon" class="detail-error">
      <text class="detail-error__text">优惠券信息不可用</text>
      <button class="detail-error__btn" @tap="goBack">返回</button>
    </view>

    <!-- 优惠券详情 -->
    <view v-else class="detail-content">
      <!-- 券头部：名称 + 状态 -->
      <view :class="['detail-header', `detail-header--${coupon.status.toLowerCase()}`]">
        <text class="detail-header__name">{{ coupon.couponName }}</text>
        <text :class="['detail-header__status', `detail-header__status--${coupon.status.toLowerCase()}`]">
          {{ getStatusText(coupon.status) }}
        </text>
      </view>

      <!-- 权益描述 -->
      <view class="detail-card">
        <text class="detail-card__title">权益说明</text>
        <text class="detail-card__content">{{ coupon.benefitDesc || '-' }}</text>
      </view>

      <!-- 有效期 -->
      <view class="detail-card">
        <text class="detail-card__title">有效期</text>
        <text class="detail-card__content">
          {{ formatDate(coupon.validFrom) }} 至 {{ formatDate(coupon.validUntil) }}
        </text>
      </view>

      <!-- 二维码区域（仅 ISSUED 展示，CV-R27） -->
      <view v-if="coupon.status === 'ISSUED'" class="detail-qr-section">
        <text class="detail-qr-section__title">出示二维码供店员扫码</text>

        <!-- 无券码（无法生成 QR） -->
        <template v-if="!coupon.couponCode">
          <view class="detail-qr detail-qr--placeholder">
            <text class="detail-qr__hint-text">二维码生成中</text>
          </view>
          <view class="detail-qr-actions">
            <view class="detail-qr-action" @tap="refreshCoupon">
              <text class="detail-qr-action__text">刷新</text>
            </view>
            <view class="detail-qr-action detail-qr-action--secondary" @tap="regenerateQr">
              <text class="detail-qr-action__text--secondary">重新生成</text>
            </view>
          </view>
        </template>

        <!-- 二维码加载中 -->
        <template v-else-if="qrState === 'loading'">
          <view class="detail-qr detail-qr--placeholder">
            <text>二维码加载中...</text>
          </view>
          <view class="detail-qr-action" @tap="retryQr">
            <text class="detail-qr-action__text">点击重试</text>
          </view>
        </template>

        <!-- 二维码加载失败 -->
        <template v-else-if="qrState === 'error'">
          <view class="detail-qr detail-qr--placeholder">
            <text class="detail-qr__error-text">二维码加载失败</text>
            <text class="detail-qr__hint-sub">
              或出示券码 {{ formatCouponCode(coupon.couponCode) }}
            </text>
          </view>
          <view class="detail-qr-action" @tap="retryQr">
            <text class="detail-qr-action__text">点击重试</text>
          </view>
        </template>

        <!-- 二维码成功：canvas 本地生成 + 券码 -->
        <view v-else class="detail-qr">
          <canvas
            :canvas-id="`couponDetailQr_${coupon.couponIssueId}`"
            class="detail-qr__canvas"
          />
          <text class="detail-qr__code">
            券码 {{ formatCouponCode(coupon.couponCode) }}
          </text>
        </view>
      </view>
    </view>
  </view>
</template>

<script setup lang="ts">
import { ref, nextTick } from 'vue'
import { onLoad, onReady } from '@dcloudio/uni-app'
import { drawTextQrToCanvas } from '@/utils/qrcode'
import { fetchMyCoupons, regenerateCouponQrCode } from '@/api/followup'
import type { MyCoupon } from '@/types/followup'

const loading = ref(true)
const coupon = ref<MyCoupon | null>(null)
const qrState = ref<'loading' | 'success' | 'error'>('loading')

onLoad((options) => {
  try {
    const raw = options?.data
    if (raw) {
      coupon.value = JSON.parse(decodeURIComponent(raw))
    }
  } catch (err) {
    console.error('解析优惠券参数失败:', err)
  }
  loading.value = false
})

// uni-app 页面 DOM 就绪后渲染二维码（onReady 比 onMounted 更晚，确保 canvas 已渲染）
onReady(async () => {
  await renderQrCode()
})

/** 刷新优惠券数据（重新拉取列表，匹配当前券） */
async function refreshCoupon() {
  if (!coupon.value?.couponIssueId) return
  uni.showLoading({ title: '刷新中...' })
  try {
    const res = await fetchMyCoupons()
    const updated = res.items?.find((c) => c.couponIssueId === coupon.value!.couponIssueId)
    if (updated) {
      coupon.value = updated
      await renderQrCode()
      uni.showToast({ title: '已刷新', icon: 'success' })
    } else {
      uni.showToast({ title: '未找到该券', icon: 'none' })
    }
  } catch (err) {
    console.error('刷新优惠券失败:', err)
    uni.showToast({ title: '刷新失败', icon: 'none' })
  } finally {
    uni.hideLoading()
  }
}

/** 重新生成二维码（调用后端接口触发 Asynq 任务） */
async function regenerateQr() {
  if (!coupon.value?.couponIssueId) return
  uni.showLoading({ title: '生成中...' })
  try {
    const res = await regenerateCouponQrCode(coupon.value.couponIssueId)
    if (res.success) {
      uni.showToast({ title: res.message || '已提交生成请求', icon: 'success' })
      // 延迟 2s 后自动刷新，给 Asynq 任务一些时间
      setTimeout(() => refreshCoupon(), 2000)
    } else {
      uni.showToast({ title: res.message || '生成失败', icon: 'none' })
    }
  } catch (err) {
    console.error('重新生成二维码失败:', err)
    uni.showToast({ title: '生成失败', icon: 'none' })
  } finally {
    uni.hideLoading()
  }
}

/** 渲染二维码（weapp-qrcode 本地生成，无需下载远程图片） */
async function renderQrCode() {
  // 有 couponCode 即可本地生成 QR（不再依赖 couponQrImageUrl 下载）
  if (!coupon.value?.couponCode || !coupon.value.couponIssueId) {
    return
  }
  qrState.value = 'loading'

  try {
    await nextTick()
    // 给 canvas 更多时间渲染
    await new Promise((resolve) => setTimeout(resolve, 100))
    // QR 内容格式：{"t":"VC","code":"<券码>"}（与后端 renderAndUploadCouponPng 一致）
    const qrContent = JSON.stringify({ t: 'VC', code: coupon.value.couponCode })
    const ok = drawTextQrToCanvas(
      `couponDetailQr_${coupon.value.couponIssueId}`,
      qrContent,
      210,
    )
    qrState.value = ok ? 'success' : 'error'
    if (!ok) {
      uni.showToast({ title: '二维码生成失败', icon: 'none' })
    }
  } catch (err) {
    console.error('二维码渲染异常:', err)
    qrState.value = 'error'
    uni.showToast({ title: '二维码加载失败', icon: 'none' })
  }
}

/** 点击重试二维码 */
function retryQr() {
  renderQrCode()
}

function goBack() {
  uni.navigateBack()
}

function formatDate(dateStr: string): string {
  if (!dateStr) return '-'
  try {
    const date = new Date(dateStr)
    const year = date.getFullYear()
    const month = String(date.getMonth() + 1).padStart(2, '0')
    const day = String(date.getDate()).padStart(2, '0')
    return `${year}-${month}-${day}`
  } catch {
    return dateStr
  }
}

function getStatusText(status: string): string {
  const statusMap: Record<string, string> = {
    ISSUED: '可使用',
    USED: '已使用',
    EXPIRED: '已过期',
  }
  return statusMap[status] || status
}

/** 券码格式化（8 位分两组 4-4） */
function formatCouponCode(code: string): string {
  if (!code || code.length !== 8) return code
  return `${code.slice(0, 4)} ${code.slice(4, 8)}`
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.coupon-detail-page {
  min-height: 100vh;
  background: #f9fafb;
  padding: 32rpx;
}

/* --- 加载/错误态 --- */
.detail-loading,
.detail-error {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  min-height: 60vh;
}
.detail-loading__text,
.detail-error__text {
  font-size: 30rpx;
  color: #6b7280;
  margin-bottom: 32rpx;
}
.detail-error__btn {
  padding: 20rpx 48rpx;
  border-radius: 16rpx;
  font-size: 28rpx;
  color: #ffffff;
  background-color: $orange-primary;
  border: none;
}
.detail-error__btn::after {
  border: none;
}

/* --- 详情内容 --- */
.detail-content {
  display: flex;
  flex-direction: column;
  gap: 24rpx;
}

/* --- 券头部 --- */
.detail-header {
  background: #ffffff;
  border-radius: 24rpx;
  padding: 40rpx 32rpx;
  box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.05);
  display: flex;
  justify-content: space-between;
  align-items: center;
  border-left: 8rpx solid $orange-primary;
}
.detail-header--used {
  border-left-color: #9ca3af;
  opacity: 0.7;
}
.detail-header--expired {
  border-left-color: #ef4444;
  opacity: 0.7;
}
.detail-header__name {
  font-size: 36rpx;
  font-weight: bold;
  color: #111827;
}
.detail-header__status {
  font-size: 24rpx;
  padding: 8rpx 20rpx;
  border-radius: 12rpx;
  font-weight: 500;
}
.detail-header__status--issued {
  background: #fff7ed;
  color: $orange-primary;
}
.detail-header__status--used {
  background: #f3f4f6;
  color: #6b7280;
}
.detail-header__status--expired {
  background: #fef2f2;
  color: #ef4444;
}

/* --- 信息卡片 --- */
.detail-card {
  background: #ffffff;
  border-radius: 24rpx;
  padding: 32rpx;
  box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.05);
}
.detail-card__title {
  display: block;
  font-size: 28rpx;
  color: #6b7280;
  margin-bottom: 12rpx;
}
.detail-card__content {
  display: block;
  font-size: 30rpx;
  color: #111827;
  line-height: 1.6;
}

/* --- 二维码区域 --- */
.detail-qr-section {
  background: #ffffff;
  border-radius: 24rpx;
  padding: 32rpx;
  box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.05);
  display: flex;
  flex-direction: column;
  align-items: center;
}
.detail-qr-section__title {
  font-size: 28rpx;
  color: #6b7280;
  margin-bottom: 24rpx;
}
.detail-qr {
  display: flex;
  flex-direction: column;
  align-items: center;
}
.detail-qr__canvas {
  /* 与 weapp-qrcode 绘制尺寸（210×210px）对齐：375 标准屏 420rpx = 210px；
     修复 Bug-008 后视觉尺寸偏大（原 600rpx=300px），回收到 420rpx 更符合手机出示习惯 */
  width: 420rpx;
  height: 420rpx;
}
.detail-qr__code {
  font-size: 28rpx;
  color: #6b7280;
  margin-top: 16rpx;
  letter-spacing: 2rpx;
}
.detail-qr--placeholder {
  /* 与 canvas 视觉占位保持一致（含兜底提示/加载/失败三态） */
  width: 420rpx;
  height: 420rpx;
  background: #f3f4f6;
  border-radius: 16rpx;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  font-size: 28rpx;
  color: #9ca3af;
}
.detail-qr__error-text {
  font-size: 28rpx;
  color: #ef4444;
  margin-bottom: 12rpx;
}
.detail-qr__hint-text {
  font-size: 28rpx;
  color: #9ca3af;
  margin-bottom: 8rpx;
}
.detail-qr__hint-sub {
  font-size: 22rpx;
  color: #9ca3af;
  margin-top: 8rpx;
  text-align: center;
}
.detail-qr__image {
  width: 300rpx;
  height: 300rpx;
  border-radius: 16rpx;
}
/* 操作按钮容器（二维码区域下方，横向排列） */
.detail-qr-actions {
  display: flex;
  gap: 24rpx;
  margin-top: 24rpx;
  justify-content: center;
}
/* 操作按钮（主按钮） */
.detail-qr-action {
  padding: 16rpx 48rpx;
  background: $orange-primary;
  border-radius: 32rpx;
}
.detail-qr-action__text {
  font-size: 26rpx;
  color: #ffffff;
  font-weight: 500;
}
/* 操作按钮（次按钮：重新生成） */
.detail-qr-action--secondary {
  background: #ffffff;
  border: 2rpx solid $orange-primary;
}
.detail-qr-action__text--secondary {
  font-size: 26rpx;
  color: $orange-primary;
  font-weight: 500;
}
</style>
