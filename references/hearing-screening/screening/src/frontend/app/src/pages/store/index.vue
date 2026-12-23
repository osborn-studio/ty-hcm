<!-- src/frontend/app/src/pages/store/index.vue -->
<!-- 门店码落地页：微信相机直接扫门店二维码时打开（pages/store/index?id=xxx&verifyCode=xxx） -->
<!-- 流程：取门店ID → 已登录则记录到店+跳核销码页，未登录则跳登录页（登录后回跳此页） -->
<template>
  <view class="store-landing">
    <!-- 加载态 -->
    <view v-if="loading" class="store-landing__loading">
      <text class="store-landing__loading-text">正在处理...</text>
    </view>

    <!-- 错误态 -->
    <view v-else-if="errorMsg" class="store-landing__error">
      <text class="store-landing__error-icon">😥</text>
      <text class="store-landing__error-text">{{ errorMsg }}</text>
      <button class="store-landing__btn" @tap="goHome">返回首页</button>
    </view>
  </view>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { onLoad } from '@dcloudio/uni-app'
import { useUserStore } from '@/stores/user'
import { fetchStore, recordStoreVisit } from '@/api/stores'

const userStore = useUserStore()

const loading = ref(true)
const errorMsg = ref('')
const storeId = ref(0)

// 页面参数（微信直接扫码进入时，query 参数自动注入）
onLoad((query) => {
  const id = query?.id ? Number(query.id) : 0
  if (!id || Number.isNaN(id)) {
    loading.value = false
    errorMsg.value = '二维码参数无效'
    return
  }
  storeId.value = id
  // 延迟到 onMounted 后处理（确保 userStore 就绪）
})

onMounted(async () => {
  if (!storeId.value) return
  await handleStoreArrival(storeId.value)
})

async function handleStoreArrival(id: number) {
  loading.value = true
  errorMsg.value = ''

  // 未登录 → 跳登录页（登录后回到此页）
  if (!userStore.token) {
    uni.showToast({ title: '请先登录', icon: 'none', duration: 1500 })
    setTimeout(() => {
      uni.navigateTo({
        url: `/pages/login/login?redirect=/pages/store/index?id=${id}`,
      })
    }, 300)
    loading.value = false
    return
  }

  try {
    // 取门店信息（验证门店存在）
    const res = await fetchStore(id)
    if (!res.store) {
      errorMsg.value = '门店不存在或已停用'
      return
    }

    // 缓存归属门店
    uni.setStorageSync('homeStoreId', id)
    uni.setStorageSync('homeStore', res.store)

    // 记录到店（异步，不阻塞）
    try {
      await recordStoreVisit(id)
    } catch (err) {
      console.warn('记录到店失败:', err)
    }

    // 跳核销码页（replace 防止用户返回此中转页）
    uni.redirectTo({ url: '/pages/survey/verification' })
  } catch {
    errorMsg.value = '门店信息获取失败，请重试'
  } finally {
    loading.value = false
  }
}

function goHome() {
  uni.reLaunch({ url: '/pages/home/home' })
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.store-landing {
  min-height: 100vh;
  background: #f9fafb;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 48rpx 32rpx;
}

.store-landing__loading {
  text-align: center;
}

.store-landing__loading-text {
  font-size: 32rpx;
  color: #6b7280;
}

.store-landing__error {
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 24rpx;
}

.store-landing__error-icon {
  font-size: 80rpx;
}

.store-landing__error-text {
  font-size: 30rpx;
  color: #374151;
}

.store-landing__btn {
  margin-top: 32rpx;
  padding: 24rpx 64rpx;
  border-radius: 24rpx;
  background: $orange-primary;
  color: #fff;
  font-size: 30rpx;
  border: none;
}

.store-landing__btn::after {
  border: none;
}
</style>
