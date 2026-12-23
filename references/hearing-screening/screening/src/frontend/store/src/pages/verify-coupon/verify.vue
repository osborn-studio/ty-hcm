<!--
  券核销确认页（CV-02；克隆 verify.vue，券字段 + verifyCoupon + 幂等 alreadyUsed）
-->
<template>
	<view class="verify-page">
		<PageHeader title="券核销确认" variant="light" />

		<scroll-view scroll-y class="verify-scroll">
			<view class="verify-content">
				<!-- 成功识别提示 -->
				<view class="verify-success">
					<view class="verify-success__icon">✓</view>
					<view class="verify-success__text">已识别优惠券</view>
				</view>

				<!-- 券信息卡片 -->
				<view class="subject-card">
					<view class="subject-card__id-section">
						<view class="subject-card__id-label">券名</view>
						<view class="subject-card__id-value">{{ coupon.couponName || '--' }}</view>
					</view>
					<view class="subject-card__info-grid">
						<view class="subject-card__info-item">
							<view class="subject-card__info-label">权益</view>
							<view class="subject-card__info-value">{{ coupon.benefitDesc || '--' }}</view>
						</view>
						<view class="subject-card__info-item">
							<view class="subject-card__info-label">受试者编号</view>
							<view class="subject-card__info-value">{{ coupon.subjectNo || '--' }}</view>
						</view>
						<view class="subject-card__info-item">
							<view class="subject-card__info-label">有效期至</view>
							<view class="subject-card__info-value">{{ formatDate(coupon.validUntil) }}</view>
						</view>
						<view class="subject-card__info-item">
							<view class="subject-card__info-label">状态</view>
							<view class="subject-card__info-status">{{ statusText }}</view>
						</view>
					</view>
				</view>

				<view class="verify-tip">
					<view class="verify-tip__icon">ℹ</view>
					<view class="verify-tip__text">核对优惠券信息无误后点击下方按钮完成核销。</view>
				</view>

				<view class="verify-actions">
					<view
						class="verify-actions__btn"
						:class="submitting ? 'verify-actions__btn--loading' : 'verify-actions__btn--active'"
						@click="handleVerify"
					>
						<view class="verify-actions__btn-icon">🎟️</view>
						<view class="verify-actions__btn-text">{{ submitting ? '核销中...' : '确认核销' }}</view>
					</view>
				</view>
			</view>
		</scroll-view>

		<AlertModal
			:visible="alertShow"
			:message="alertMessage"
			:type="alertType"
			@close="alertShow = false"
		/>
	</view>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import PageHeader from '@/components/PageHeader.vue'
import AlertModal from '@/components/AlertModal.vue'
import { verifyCoupon } from '@/api/coupon'

interface CouponPreview {
	couponName?: string
	benefitDesc?: string
	subjectNo?: string
	status?: 'ISSUED' | 'USED' | 'EXPIRED'
	validUntil?: string
}

const coupon = ref<CouponPreview>({})
const couponCode = ref('')
const submitting = ref(false)

const alertShow = ref(false)
const alertMessage = ref('')
const alertType = ref<'success' | 'error' | 'info'>('info')

function showAlert(message: string, type: 'success' | 'error' | 'info' = 'info') {
	alertMessage.value = message
	alertType.value = type
	alertShow.value = true
}

const statusText = computed(() => {
	switch (coupon.value.status) {
		case 'ISSUED': return '待核销'
		case 'USED': return '已使用'
		case 'EXPIRED': return '已过期'
		default: return coupon.value.status || '-'
	}
})

function formatDate(dateStr?: string): string {
	if (!dateStr) return '-'
	try {
		const d = new Date(dateStr)
		return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
	} catch {
		return dateStr
	}
}

onMounted(() => {
	const code = uni.getStorageSync('currentCouponCode')
	const saved = uni.getStorageSync('currentCouponPreview')
	if (code) couponCode.value = code
	if (saved) {
		try {
			coupon.value = JSON.parse(saved)
		} catch {
			coupon.value = {}
		}
	}
})

async function handleVerify() {
	if (submitting.value) return
	submitting.value = true
	try {
		const res = await verifyCoupon({ couponCode: couponCode.value })
		const data = res.data
		// 幂等命中（CV-R07）：提示「该券已使用」仍跳成功页
		if (data?.alreadyUsed) {
			showAlert('该券已使用', 'info')
		}
		uni.setStorageSync('lastCouponVerifyResult', JSON.stringify(data))
		uni.setStorageSync('lastCouponVerifyTime', new Date().toISOString())
		uni.redirectTo({ url: '/pages/verify-coupon/success' })
	} catch (err: any) {
		const msg = err?.message || err?.msg || '核销失败，请重试'
		showAlert(msg, 'error')
	} finally {
		submitting.value = false
	}
}
</script>

<style scoped>
.verify-page { display: flex; flex-direction: column; height: 100vh; background-color: #f9fafb; }
.verify-scroll { flex: 1; overflow: hidden; }
.verify-content { padding: 32rpx; }
.verify-success { display: flex; flex-direction: column; align-items: center; margin-bottom: 48rpx; }
.verify-success__icon { width: 128rpx; height: 128rpx; background-color: #d1fae5; color: #10b981; border-radius: 50%; display: flex; align-items: center; justify-content: center; font-size: 64rpx; font-weight: bold; margin-bottom: 24rpx; }
.verify-success__text { font-size: 28rpx; color: #6b7280; }
.subject-card { background-color: #ffffff; border-radius: 48rpx; padding: 48rpx; box-shadow: 0 2rpx 8rpx rgba(0,0,0,0.03); border: 2rpx solid #f3f4f6; }
.subject-card__id-section { margin-bottom: 32rpx; }
.subject-card__id-label { font-size: 24rpx; color: #9ca3af; margin-bottom: 8rpx; }
.subject-card__id-value { font-size: 40rpx; font-weight: bold; color: #FF6B35; }
.subject-card__info-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 24rpx; padding-top: 32rpx; border-top: 2rpx solid #f9fafb; }
.subject-card__info-item { display: flex; flex-direction: column; gap: 4rpx; }
.subject-card__info-label { font-size: 20rpx; color: #9ca3af; }
.subject-card__info-value { font-size: 28rpx; font-weight: 500; color: #111827; }
.subject-card__info-status { display: inline-block; padding: 4rpx 16rpx; background-color: #fff5f2; color: #FF6B35; font-size: 22rpx; font-weight: 500; border-radius: 8rpx; }
.verify-tip { margin-top: 32rpx; display: flex; gap: 12rpx; padding: 0 16rpx; }
.verify-tip__icon { font-size: 28rpx; color: #9ca3af; margin-top: 4rpx; }
.verify-tip__text { font-size: 24rpx; color: #9ca3af; line-height: 1.6; }
.verify-actions { margin-top: 64rpx; padding-bottom: 64rpx; }
.verify-actions__btn { width: 100%; height: 128rpx; border-radius: 32rpx; display: flex; align-items: center; justify-content: center; gap: 16rpx; box-shadow: 0 8rpx 24rpx rgba(255,107,53,0.3); }
.verify-actions__btn--active { background: linear-gradient(135deg, #FF6B35 0%, #FF8E66 100%); }
.verify-actions__btn--active:active { transform: scale(0.98); }
.verify-actions__btn--loading { background-color: #d1d5db; }
.verify-actions__btn-icon { font-size: 40rpx; }
.verify-actions__btn-text { font-size: 36rpx; font-weight: bold; color: #ffffff; }
</style>
