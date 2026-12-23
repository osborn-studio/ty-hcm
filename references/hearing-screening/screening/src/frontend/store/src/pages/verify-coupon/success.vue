<!--
  券核销成功页（CV-02；克隆 success.vue，券结果字段 + 清 coupon storage）
-->
<template>
	<view class="success-page">
		<PageHeader title="券核销成功" variant="light" />

		<scroll-view scroll-y class="success-scroll">
			<view class="success-content">
				<!-- 成功动画 -->
				<view class="success-animation">
					<view class="success-animation__icon">✓</view>
				</view>
				<view class="success-title">券核销成功</view>
				<view class="success-desc">优惠券已登记使用</view>

				<!-- 券信息卡片 -->
				<view class="info-card">
					<view class="info-card__header">
						<view class="info-card__avatar">
							<view class="info-card__avatar-text">🎟️</view>
						</view>
						<view class="info-card__name-section">
							<view class="info-card__name">{{ result.couponName || '--' }}</view>
							<view class="info-card__subtitle">{{ result.subjectNo || '--' }}</view>
						</view>
					</view>

					<view class="info-card__list">
						<view class="info-card__row">
							<view class="info-card__label">核销时间</view>
							<view class="info-card__value">{{ verifyTime }}</view>
						</view>
					</view>
				</view>

				<!-- 返回首页按钮 -->
				<view class="success-actions">
					<view class="success-actions__btn" @click="goHome">
						<view class="success-actions__btn-text">返回首页</view>
					</view>
				</view>
			</view>
		</scroll-view>
	</view>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import PageHeader from '@/components/PageHeader.vue'

interface CouponVerifyResult {
	couponName?: string
	subjectNo?: string
	status?: string
	usedAt?: string
	alreadyUsed?: boolean
}

const result = ref<CouponVerifyResult>({})
const verifyTime = ref('')

onMounted(() => {
	const saved = uni.getStorageSync('lastCouponVerifyResult')
	const time = uni.getStorageSync('lastCouponVerifyTime')
	if (saved) {
		try {
			result.value = JSON.parse(saved)
		} catch {
			result.value = {}
		}
	}
	if (time) {
		const d = new Date(time)
		verifyTime.value = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
	} else if (result.value.usedAt) {
		verifyTime.value = result.value.usedAt.replace('T', ' ').slice(0, 16)
	}
})

function goHome() {
	// 清理券核销 storage（独立 key，不碰回访核销流）
	uni.removeStorageSync('currentCouponCode')
	uni.removeStorageSync('currentCouponPreview')
	uni.removeStorageSync('lastCouponVerifyResult')
	uni.removeStorageSync('lastCouponVerifyTime')
	uni.reLaunch({ url: '/pages/home/home' })
}
</script>

<style scoped>
.success-page { display: flex; flex-direction: column; height: 100vh; background-color: #f9fafb; }
.success-scroll { flex: 1; overflow: hidden; }
.success-content { padding: 32rpx; display: flex; flex-direction: column; align-items: center; padding-bottom: 64rpx; }
.success-animation { width: 200rpx; height: 200rpx; background-color: #d1fae5; border-radius: 50%; display: flex; align-items: center; justify-content: center; margin-bottom: 32rpx; animation: success-bounce 0.6s cubic-bezier(0.175, 0.885, 0.32, 1.275) forwards; }
@keyframes success-bounce { 0% { transform: scale(0); opacity: 0; } 60% { transform: scale(1.1); opacity: 1; } 80% { transform: scale(0.95); } 100% { transform: scale(1); } }
.success-animation__icon { font-size: 100rpx; color: #10b981; font-weight: bold; }
.success-title { font-size: 48rpx; font-weight: bold; color: #10b981; margin-bottom: 16rpx; }
.success-desc { font-size: 28rpx; color: #6b7280; margin-bottom: 48rpx; }
.info-card { width: 100%; background-color: #ffffff; border-radius: 32rpx; padding: 48rpx; box-shadow: 0 2rpx 8rpx rgba(0,0,0,0.03); border: 2rpx solid #f3f4f6; }
.info-card__header { display: flex; align-items: center; gap: 24rpx; padding-bottom: 32rpx; border-bottom: 2rpx solid #f9fafb; margin-bottom: 32rpx; }
.info-card__avatar { width: 96rpx; height: 96rpx; border-radius: 50%; background-color: #fff5f2; display: flex; align-items: center; justify-content: center; }
.info-card__avatar-text { font-size: 56rpx; }
.info-card__name-section { display: flex; flex-direction: column; }
.info-card__name { font-size: 36rpx; font-weight: bold; color: #111827; }
.info-card__subtitle { font-size: 24rpx; color: #6b7280; margin-top: 4rpx; }
.info-card__list { display: flex; flex-direction: column; gap: 24rpx; }
.info-card__row { display: flex; justify-content: space-between; align-items: center; }
.info-card__label { font-size: 28rpx; color: #9ca3af; }
.info-card__value { font-size: 28rpx; color: #111827; font-weight: 500; }
.success-actions { width: 100%; margin-top: 64rpx; }
.success-actions__btn { width: 100%; padding: 32rpx 0; background: linear-gradient(135deg, #FF8E64 0%, #FF6B35 100%); border-radius: 48rpx; text-align: center; box-shadow: 0 8rpx 24rpx rgba(255,107,53,0.3); }
.success-actions__btn:active { transform: scale(0.98); }
.success-actions__btn-text { font-size: 36rpx; font-weight: bold; color: #ffffff; }
</style>
