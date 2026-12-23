<template>
  <view class="store-list-page">
    <!-- 加载中 -->
    <view v-if="loading" class="store-loading">
      <text>加载中...</text>
    </view>

    <!-- 空态 -->
    <view v-else-if="stores.length === 0" class="store-empty">
      <text class="store-empty__text">暂无可用门店</text>
      <button class="store-empty__btn" @tap="loadStores">重试</button>
    </view>

    <!-- 门店列表 -->
    <view v-else class="store-list">
      <view
        v-for="store in stores"
        :key="store.storeId"
        class="store-card"
        :class="{ 'store-card--current': isCurrentStore(store) }"
        @tap="selectStore(store)"
      >
        <view class="store-card__main">
          <view class="store-card__header">
            <text class="store-card__name">🏪 {{ store.name }}</text>
            <text v-if="isCurrentStore(store)" class="store-card__current">✓ 当前归属</text>
          </view>
          <text v-if="store.distance > 0" class="store-card__distance">
            📍 {{ formatDistance(store.distance) }}
          </text>
          <text class="store-card__address">{{ store.address || '暂无地址' }}</text>
        </view>
      </view>
    </view>
  </view>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { onLoad } from '@dcloudio/uni-app'
import { fetchStores } from '@/api/stores'
import { formatDistance } from '@/utils/geo'
import type { StoreInfo } from '@/types/stores'

const loading = ref(false)
const stores = ref<StoreInfo[]>([])

onLoad(async () => {
  await loadStores()
})

async function loadStores() {
  loading.value = true
  try {
    const cached = uni.getStorageSync('userLocation')
    const params: { latitude?: number; longitude?: number; limit?: number } = { limit: 50 }
    if (cached?.latitude && cached?.longitude) {
      params.latitude = cached.latitude
      params.longitude = cached.longitude
    }
    const res = await fetchStores(params)
    stores.value = res.stores ?? []
  } catch (err) {
    console.error('[StoreList] fetch failed:', err)
    uni.showToast({ title: '加载失败', icon: 'none' })
  } finally {
    loading.value = false
  }
}

function selectStore(store: StoreInfo) {
  // 更新归属门店缓存
  uni.setStorageSync('homeStoreId', store.storeId)
  uni.setStorageSync('homeStore', store)
  uni.showToast({ title: '已选择', icon: 'success' })
  setTimeout(() => uni.navigateBack(), 800)
}

function isCurrentStore(store: StoreInfo): boolean {
  const currentId = uni.getStorageSync('homeStoreId')
  return store.storeId === currentId
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.store-list-page {
  min-height: 100vh;
  background-color: #f9fafb;
  padding: 32rpx;
}

.store-loading,
.store-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  min-height: 60vh;
}

.store-empty__text {
  font-size: 28rpx;
  color: #9ca3af;
  margin-bottom: 24rpx;
}

.store-empty__btn {
  padding: 20rpx 48rpx;
  border-radius: 16rpx;
  font-size: 28rpx;
  color: #ffffff;
  background-color: $orange-primary;
  border: none;
}

.store-empty__btn::after {
  border: none;
}

.store-list {
  display: flex;
  flex-direction: column;
  gap: 24rpx;
}

.store-card {
  background-color: #ffffff;
  border-radius: 24rpx;
  padding: 32rpx;
  box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.05);
}

.store-card--current {
  border: 2rpx solid $orange-primary;
}

.store-card__main {
  display: flex;
  flex-direction: column;
  gap: 12rpx;
}

.store-card__header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.store-card__name {
  font-size: 32rpx;
  font-weight: 500;
  color: #111827;
}

.store-card__current {
  font-size: 24rpx;
  color: $orange-primary;
  font-weight: 500;
}

.store-card__distance {
  font-size: 26rpx;
  color: $orange-primary;
}

.store-card__address {
  font-size: 26rpx;
  color: #6b7280;
  overflow: hidden;
  text-overflow: ellipsis;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
}
</style>
