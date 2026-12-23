<!-- src/frontend/app/src/pages/coupon/coupon-list.vue -->
<!-- 优惠券列表页：接入 GetMyCoupons API，展示用户优惠券 -->
<template>
  <view class="coupon-page">
    <view class="coupon-header">
      <text class="coupon-header__title">我的优惠券</text>
      <text class="coupon-header__count">{{ coupons.length }}张</text>
    </view>

    <!-- 加载态 -->
    <view v-if="loading" class="coupon-loading">
      <text class="coupon-loading__text">加载中...</text>
    </view>

    <!-- 空状态 -->
    <view v-else-if="coupons.length === 0" class="coupon-empty">
      <text class="coupon-empty__icon">🎫</text>
      <text class="coupon-empty__text">暂无优惠券</text>
      <text class="coupon-empty__hint">完成听力筛查后，工作人员会为您发放优惠券</text>
    </view>

    <!-- 优惠券列表 -->
    <view v-else class="coupon-list">
      <view
        v-for="(coupon, index) in coupons"
        :key="coupon.couponIssueId || index"
        :class="['coupon-item', `coupon-item--${coupon.status.toLowerCase()}`]"
        @tap="goToDetail(coupon)"
      >
        <view class="coupon-item__left">
          <text class="coupon-item__name">{{ coupon.couponName }}</text>
          <text class="coupon-item__validity">
            有效期：{{ formatDate(coupon.validFrom) }} 至 {{ formatDate(coupon.validUntil) }}
          </text>
        </view>
        <view class="coupon-item__right">
          <text :class="['coupon-item__status', `coupon-item__status--${coupon.status.toLowerCase()}`]">
            {{ getStatusText(coupon.status) }}
          </text>
        </view>
      </view>
    </view>
  </view>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { fetchMyCoupons } from '@/api/followup'
import type { MyCoupon } from '@/types/followup'

const loading = ref(true)
const coupons = ref<MyCoupon[]>([])

onMounted(async () => {
  await loadCoupons()
})

async function loadCoupons() {
  loading.value = true
  try {
    const res = await fetchMyCoupons()
    coupons.value = res.items || []
  } catch (err) {
    console.error('加载优惠券失败:', err)
    uni.showToast({ title: '加载失败', icon: 'none' })
  } finally {
    loading.value = false
  }
}

/** 跳转优惠券详情 */
function goToDetail(coupon: MyCoupon) {
  uni.navigateTo({
    url: `/pages/coupon/coupon-detail?data=${encodeURIComponent(JSON.stringify(coupon))}`,
  })
}

/**
 * 格式化日期
 */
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

/**
 * 获取优惠券状态文本
 */
function getStatusText(status: string): string {
  const statusMap: Record<string, string> = {
    ISSUED: '可使用',
    USED: '已使用',
    EXPIRED: '已过期',
  }
  return statusMap[status] || status
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.coupon-page {
  min-height: 100vh;
  background: #f9fafb;
  padding: 32rpx;
}
.coupon-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 32rpx;
  padding: 0 16rpx;
}
.coupon-header__title {
  font-size: 36rpx;
  font-weight: bold;
  color: #111827;
}
.coupon-header__count {
  font-size: 28rpx;
  color: #6b7280;
}
.coupon-loading {
  padding: 120rpx 0;
  text-align: center;
}
.coupon-loading__text {
  font-size: 28rpx;
  color: #9ca3af;
}
.coupon-empty {
  padding: 120rpx 0;
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
}
.coupon-empty__icon {
  font-size: 96rpx;
  margin-bottom: 24rpx;
}
.coupon-empty__text {
  font-size: 32rpx;
  color: #6b7280;
  margin-bottom: 12rpx;
}
.coupon-empty__hint {
  font-size: 24rpx;
  color: #9ca3af;
  line-height: 1.6;
}
.coupon-list {
  display: flex;
  flex-direction: column;
  gap: 24rpx;
}
.coupon-item {
  background: #fff;
  border-radius: 20rpx;
  padding: 32rpx;
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: flex-start;
  box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.04);
  border-left: 8rpx solid $orange-primary;
}
.coupon-item--used {
  border-left-color: #9ca3af;
  opacity: 0.6;
}
.coupon-item--expired {
  border-left-color: #ef4444;
  opacity: 0.6;
}
.coupon-item__left {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 12rpx;
}
.coupon-item__name {
  font-size: 32rpx;
  font-weight: bold;
  color: #111827;
}
.coupon-item__validity {
  font-size: 24rpx;
  color: #9ca3af;
}
.coupon-item__right {
  margin-left: 24rpx;
}
.coupon-item__status {
  font-size: 24rpx;
  padding: 8rpx 20rpx;
  border-radius: 12rpx;
  font-weight: 500;
}
.coupon-item__status--issued {
  background: #fff7ed;
  color: $orange-primary;
}
.coupon-item__status--used {
  background: #f3f4f6;
  color: #6b7280;
}
.coupon-item__status--expired {
  background: #fef2f2;
  color: #ef4444;
}
</style>
