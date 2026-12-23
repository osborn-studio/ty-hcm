<template>
  <view class="store-detail-page">
    <!-- 加载中 -->
    <view v-if="loading" class="store-loading">
      <text>加载中...</text>
    </view>

    <!-- 错误态 -->
    <view v-else-if="errorText" class="store-error">
      <text class="store-error__text">{{ errorText }}</text>
      <button class="store-error__btn" @tap="goBack">返回</button>
    </view>

    <!-- 门店详情 -->
    <view v-else-if="store" class="store-content">
      <!-- 门店名称 + 距离 -->
      <view class="store-header">
        <text class="store-header__name">{{ store.name }}</text>
        <text v-if="distanceText" class="store-header__distance">📍 距您 {{ distanceText }}</text>
      </view>

      <!-- 门店地址 -->
      <view class="store-card">
        <text class="store-card__title">门店地址</text>
        <text class="store-card__content">{{ store.address || '暂无地址' }}</text>
        <view
          v-if="store.latitude && store.longitude"
          class="store-card__action"
          @tap="openMapNav"
        >
          <text>导航到此处 ›</text>
        </view>
      </view>

      <!-- 联系电话 -->
      <view v-if="store.phone" class="store-card">
        <text class="store-card__title">联系电话</text>
        <text class="store-card__content">{{ store.phone }}</text>
        <view class="store-card__action" @tap="makePhoneCall">
          <text>拨打电话 ›</text>
        </view>
      </view>

      <!-- 客服二维码 -->
      <view v-if="store.customerServiceQrUrl" class="store-card">
        <text class="store-card__title">客服二维码</text>
        <image
          :src="store.customerServiceQrUrl"
          mode="aspectFit"
          class="store-qr-image"
          show-menu-by-longpress
          @error="qrLoadError = true"
        />
        <view v-if="qrLoadError" class="store-qr-placeholder">
          <text>二维码暂不可用</text>
        </view>
      </view>

      <!-- 到店预约按钮 -->
      <view class="store-actions">
        <button
          v-if="store.phone"
          class="store-appointment-btn"
          @tap="handleAppointment"
        >
          📅 到店预约
        </button>
        <button v-else class="store-appointment-btn store-appointment-btn--disabled" disabled>
          该门店暂不支持预约
        </button>
      </view>
    </view>
  </view>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { onLoad } from '@dcloudio/uni-app'
import { fetchStore } from '@/api/stores'
import { haversineDistance, formatDistance } from '@/utils/geo'
import type { StoreInfo } from '@/types/stores'

const loading = ref(false)
const errorText = ref('')
const store = ref<StoreInfo | null>(null)
const distanceText = ref('')
const qrLoadError = ref(false)

onLoad(async (options) => {
  const storeId = Number(options?.storeId)
  if (!storeId) {
    uni.showToast({ title: '参数错误', icon: 'none' })
    return
  }

  loading.value = true
  errorText.value = ''
  try {
    const res = await fetchStore(storeId)
    store.value = res.store
    // 计算距离（前端 Haversine）
    computeDistance()
  } catch (err: any) {
    console.error('[StoreDetail] fetch failed:', err)
    if (err?.code === 404) {
      errorText.value = '门店信息不可用'
    } else {
      uni.showToast({ title: '加载失败', icon: 'none' })
    }
  } finally {
    loading.value = false
  }
})

function computeDistance() {
  const cached = uni.getStorageSync('userLocation')
  if (!cached?.latitude || !cached?.longitude || !store.value?.latitude || !store.value?.longitude) {
    distanceText.value = ''
    return
  }
  const meters = haversineDistance(
    cached.latitude,
    cached.longitude,
    store.value.latitude,
    store.value.longitude,
  )
  distanceText.value = formatDistance(meters)
}

function openMapNav() {
  if (!store.value?.latitude || !store.value?.longitude) return
  uni.openLocation({
    latitude: store.value.latitude,
    longitude: store.value.longitude,
    name: store.value.name,
    address: store.value.address,
    fail: () => {
      uni.showToast({ title: '导航功能不可用', icon: 'none' })
    },
  })
}

function makePhoneCall() {
  if (!store.value?.phone) return
  uni.makePhoneCall({
    phoneNumber: store.value.phone,
    fail: () => {
      uni.showToast({ title: '拨号功能不可用', icon: 'none' })
    },
  })
}

function handleAppointment() {
  if (!store.value?.phone) return
  uni.showModal({
    title: '到店预约',
    content: `即将拨打门店电话 ${store.value.phone}，是否继续？`,
    success: (res) => {
      if (res.confirm) {
        uni.makePhoneCall({ phoneNumber: store.value.phone })
      }
    },
  })
}

function goBack() {
  uni.navigateBack()
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.store-detail-page {
  min-height: 100vh;
  background-color: #f9fafb;
  padding: 32rpx;
}

.store-loading,
.store-error {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  min-height: 60vh;
}

.store-error__text {
  font-size: 30rpx;
  color: #6b7280;
  margin-bottom: 32rpx;
}

.store-error__btn {
  padding: 20rpx 48rpx;
  border-radius: 16rpx;
  font-size: 28rpx;
  color: #ffffff;
  background-color: $orange-primary;
  border: none;
}

.store-error__btn::after {
  border: none;
}

.store-content {
  display: flex;
  flex-direction: column;
  gap: 24rpx;
}

/* --- 门店头部 --- */
.store-header {
  background-color: #ffffff;
  border-radius: 24rpx;
  padding: 40rpx 32rpx;
  box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.05);
}

.store-header__name {
  display: block;
  font-size: 36rpx;
  font-weight: bold;
  color: #111827;
  margin-bottom: 16rpx;
}

.store-header__distance {
  display: block;
  font-size: 28rpx;
  color: $orange-primary;
}

/* --- 门店卡片 --- */
.store-card {
  background-color: #ffffff;
  border-radius: 24rpx;
  padding: 32rpx;
  box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.05);
}

.store-card__title {
  display: block;
  font-size: 28rpx;
  color: #6b7280;
  margin-bottom: 12rpx;
}

.store-card__content {
  display: block;
  font-size: 30rpx;
  color: #111827;
  margin-bottom: 16rpx;
}

.store-card__action {
  display: inline-block;
  padding: 16rpx 24rpx;
  background-color: #fff7ed;
  border-radius: 12rpx;
  font-size: 26rpx;
  color: $orange-primary;
}

/* --- 二维码 --- */
.store-qr-image {
  width: 100%;
  height: 400rpx;
  border-radius: 16rpx;
}

.store-qr-placeholder {
  width: 100%;
  height: 400rpx;
  background-color: #f3f4f6;
  border-radius: 16rpx;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 28rpx;
  color: #9ca3af;
}

/* --- 预约按钮 --- */
.store-actions {
  margin-top: 16rpx;
}

.store-appointment-btn {
  width: 100%;
  padding: 32rpx 0;
  border-radius: 32rpx;
  font-size: 32rpx;
  font-weight: 500;
  color: #ffffff;
  background-color: $orange-primary;
  border: none;
  box-shadow: 0 8rpx 24rpx rgba(255, 107, 53, 0.3);
}

.store-appointment-btn::after {
  border: none;
}

.store-appointment-btn--disabled {
  background-color: #d1d5db;
  color: #9ca3af;
  box-shadow: none;
}
</style>
