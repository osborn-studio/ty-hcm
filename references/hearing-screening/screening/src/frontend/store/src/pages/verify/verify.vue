<template>
	<view class="verify-page">
		<PageHeader title="核销确认" variant="light" />

		<scroll-view scroll-y class="verify-scroll">
			<view class="verify-content">
				<!-- 成功识别提示 -->
				<view class="verify-success">
					<view class="verify-success__icon">✓</view>
					<view class="verify-success__text">已成功识别受试者身份</view>
				</view>

				<!-- 受试者信息卡片 -->
				<view class="subject-card">
					<view class="subject-card__id-section">
						<view class="subject-card__id-label">受试者 ID</view>
						<view class="subject-card__id-value">{{ subject.subjectNo || '--' }}</view>
					</view>
					<view class="subject-card__info-grid">
						<!-- 姓名/年龄：有值才展示该字段，无值则不渲染该项 -->
						<view v-if="subject.name" class="subject-card__info-item">
							<view class="subject-card__info-label">姓名</view>
							<view class="subject-card__info-value">{{ subject.name }}</view>
						</view>
						<view v-if="subject.age" class="subject-card__info-item">
							<view class="subject-card__info-label">年龄</view>
							<view class="subject-card__info-value">{{ subject.age }}</view>
						</view>
						<view class="subject-card__info-item">
							<view class="subject-card__info-label">筛查类型</view>
							<view class="subject-card__info-value">{{ subject.activityName || '--' }}</view>
						</view>
						<view class="subject-card__info-item">
							<view class="subject-card__info-label">状态</view>
							<view class="subject-card__info-status">{{ statusText }}</view>
						</view>
					</view>
				</view>

				<!-- 提示信息 -->
				<view class="verify-tip">
					<view class="verify-tip__icon">ℹ</view>
					<view class="verify-tip__text">请务必核对受试者身份与屏幕显示是否一致，确认无误后点击下方按钮完成核销。</view>
				</view>

				<!-- 操作按钮 -->
				<view class="verify-actions">
					<view
						class="verify-actions__btn"
						:class="submitting ? 'verify-actions__btn--loading' : 'verify-actions__btn--active'"
						@click="handleVerify"
					>
						<view class="verify-actions__btn-icon">🛡️</view>
						<view class="verify-actions__btn-text">{{ submitting ? '核销中...' : '确认核销' }}</view>
					</view>

					<view class="verify-actions__link" @click="goResult">
						<view class="verify-actions__link-text">查看详细报告与问卷结果</view>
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
import { verify } from '@/api/verification'

interface SubjectInfo {
	subjectNo?: string
	name?: string
	age?: number
	activityName?: string
	journeyStatus?: string
	subjectId?: number
}

const subject = ref<SubjectInfo>({})
const verifyCode = ref('')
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
	switch (subject.value.journeyStatus) {
		case 'APPOINTED': return '待核销'
		case 'VERIFIED': return '已核销'
		case 'PURCHASED': return '已购机'
		default: return subject.value.journeyStatus || '待核销'
	}
})

onMounted(() => {
	const code = uni.getStorageSync('currentVerifyCode')
	const saved = uni.getStorageSync('currentSubject')
	if (code) verifyCode.value = code
	if (saved) {
		try {
			subject.value = JSON.parse(saved)
		} catch {
			subject.value = {}
		}
	}
})

async function handleVerify() {
	if (submitting.value) return
	submitting.value = true

	try {
		const res = await verify({ verifyCode: verifyCode.value })
		const data = res.data

		if (data?.alreadyVerified) {
			showAlert('该受试者已核销', 'info')
			setTimeout(() => {
				uni.navigateBack()
			}, 1500)
			return
		}

		uni.setStorageSync('lastVerifyResult', JSON.stringify(data))
		uni.setStorageSync('lastVerifyTime', new Date().toISOString())
		uni.redirectTo({ url: '/pages/verify/success' })
	} catch (err: any) {
		const msg = err?.message || err?.msg || '核销失败，请重试'
		showAlert(msg, 'error')
	} finally {
		submitting.value = false
	}
}

function goResult() {
	const subjectId = subject.value.subjectId
	if (subjectId) {
		uni.navigateTo({ url: `/pages/result/result?subjectId=${subjectId}` })
	} else {
		showAlert('受试者信息不完整', 'error')
	}
}
</script>

<style scoped>
.verify-page {
	display: flex;
	flex-direction: column;
	height: 100vh;
	background-color: #f9fafb;
}

.verify-scroll {
	flex: 1;
	overflow: hidden;
}

.verify-content {
	padding: 32rpx;
}

.verify-success {
	display: flex;
	flex-direction: column;
	align-items: center;
	margin-bottom: 48rpx;
}

.verify-success__icon {
	width: 128rpx;
	height: 128rpx;
	background-color: #d1fae5;
	color: #10b981;
	border-radius: 50%;
	display: flex;
	align-items: center;
	justify-content: center;
	font-size: 64rpx;
	font-weight: bold;
	margin-bottom: 24rpx;
}

.verify-success__text {
	font-size: 28rpx;
	color: #6b7280;
}

.subject-card {
	background-color: #ffffff;
	border-radius: 48rpx;
	padding: 48rpx;
	box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.03);
	border: 2rpx solid #f3f4f6;
}

.subject-card__id-section {
	margin-bottom: 32rpx;
}

.subject-card__id-label {
	font-size: 24rpx;
	color: #9ca3af;
	margin-bottom: 8rpx;
}

.subject-card__id-value {
	font-size: 56rpx;
	font-weight: bold;
	color: #FF6B35;
	letter-spacing: 2rpx;
}

.subject-card__info-grid {
	display: grid;
	grid-template-columns: 1fr 1fr;
	gap: 24rpx;
	padding-top: 32rpx;
	border-top: 2rpx solid #f9fafb;
}

.subject-card__info-item {
	display: flex;
	flex-direction: column;
	gap: 4rpx;
}

.subject-card__info-label {
	font-size: 20rpx;
	color: #9ca3af;
}

.subject-card__info-value {
	font-size: 28rpx;
	font-weight: 500;
	color: #111827;
}

.subject-card__info-status {
	display: inline-block;
	padding: 4rpx 16rpx;
	background-color: #fff5f2;
	color: #FF6B35;
	font-size: 22rpx;
	font-weight: 500;
	border-radius: 8rpx;
}

.verify-tip {
	margin-top: 32rpx;
	display: flex;
	gap: 12rpx;
	padding: 0 16rpx;
}

.verify-tip__icon {
	font-size: 28rpx;
	color: #9ca3af;
	margin-top: 4rpx;
}

.verify-tip__text {
	font-size: 24rpx;
	color: #9ca3af;
	line-height: 1.6;
}

.verify-actions {
	margin-top: 64rpx;
	padding-bottom: 64rpx;
}

.verify-actions__btn {
	width: 100%;
	height: 128rpx;
	border-radius: 32rpx;
	display: flex;
	align-items: center;
	justify-content: center;
	gap: 16rpx;
	box-shadow: 0 8rpx 24rpx rgba(255, 107, 53, 0.3);
}

.verify-actions__btn--active {
	background: linear-gradient(135deg, #FF6B35 0%, #FF8E66 100%);
}

.verify-actions__btn--active:active {
	transform: scale(0.98);
}

.verify-actions__btn--loading {
	background-color: #d1d5db;
}

.verify-actions__btn-icon {
	font-size: 40rpx;
}

.verify-actions__btn-text {
	font-size: 36rpx;
	font-weight: bold;
	color: #ffffff;
}

.verify-actions__link {
	margin-top: 32rpx;
	text-align: center;
}

.verify-actions__link:active {
	opacity: 0.7;
}

.verify-actions__link-text {
	font-size: 28rpx;
	color: #FF6B35;
	font-weight: 500;
}
</style>
