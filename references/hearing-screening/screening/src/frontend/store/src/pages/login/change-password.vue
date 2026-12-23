<template>
	<view class="page">
		<PageHeader title="修改密码" variant="light" :show-back="false" />

		<view class="content">
			<view class="form-card">
				<view class="form-card__title">首次登录请修改密码</view>
				<view class="form-card__desc">为了您的账号安全，请使用初始密码登录后修改密码</view>
			</view>

			<view class="form-card">
				<view class="form-card__label">旧密码</view>
				<view class="form-card__input-wrap">
					<input
						v-model="oldPassword"
						type="password"
						class="form-card__input"
						placeholder="请输入旧密码"
						placeholder-class="form-card__placeholder"
					/>
				</view>
			</view>

			<view class="form-card">
				<view class="form-card__label">新密码</view>
				<view class="form-card__input-wrap">
					<input
						v-model="newPassword"
						type="password"
						class="form-card__input"
						placeholder="请输入新密码（至少6位）"
						placeholder-class="form-card__placeholder"
					/>
				</view>
			</view>

			<view class="form-card">
				<view class="form-card__label">确认新密码</view>
				<view class="form-card__input-wrap">
					<input
						v-model="confirmPassword"
						type="password"
						class="form-card__input"
						placeholder="请再次输入新密码"
						placeholder-class="form-card__placeholder"
					/>
				</view>
			</view>
		</view>

		<view class="submit-bar">
			<view
				class="submit-btn"
				:class="isFormValid ? 'submit-btn--active' : 'submit-btn--disabled'"
				@click="handleSubmit"
			>
				<view class="submit-btn__text">{{ submitting ? '提交中...' : '确认修改' }}</view>
			</view>
		</view>

		<AlertModal
			:visible="alertShow"
			:message="alertMessage"
			:type="alertType"
			@close="alertShow = false"
		/>
	</view>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import PageHeader from '@/components/PageHeader.vue'
import AlertModal from '@/components/AlertModal.vue'
import { changePassword } from '@/api/auth'
import { useUserStore } from '@/stores/user'

const userStore = useUserStore()

const oldPassword = ref('')
const newPassword = ref('')
const confirmPassword = ref('')
const submitting = ref(false)

const alertShow = ref(false)
const alertMessage = ref('')
const alertType = ref<'success' | 'error' | 'info'>('info')

function showAlert(message: string, type: 'success' | 'error' | 'info' = 'info') {
	alertMessage.value = message
	alertType.value = type
	alertShow.value = true
}

const isFormValid = computed(
	() => oldPassword.value.length > 0 && newPassword.value.length >= 6 && confirmPassword.value.length > 0
)

async function handleSubmit() {
	if (!isFormValid.value || submitting.value) return

	if (newPassword.value.length < 6) {
		showAlert('新密码至少需要6位', 'error')
		return
	}

	if (newPassword.value !== confirmPassword.value) {
		showAlert('两次输入的新密码不一致', 'error')
		return
	}

	submitting.value = true

	try {
		await changePassword({
			oldPassword: oldPassword.value,
			newPassword: newPassword.value,
		})

		showAlert('密码修改成功，请重新登录', 'success')

		setTimeout(() => {
			userStore.logout()
			uni.reLaunch({ url: '/pages/login/login' })
		}, 1500)
	} catch (e: any) {
		const msg = e?.message || e?.msg || '密码修改失败，请重试'
		showAlert(msg, 'error')
	} finally {
		submitting.value = false
	}
}
</script>

<style scoped>
.page {
	min-height: 100vh;
	background-color: #f9fafb;
}

.content {
	padding: 24rpx 32rpx;
	padding-bottom: 160rpx;
}

.form-card {
	background-color: #ffffff;
	border-radius: 32rpx;
	padding: 32rpx;
	margin-bottom: 24rpx;
	box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.04);
}

.form-card__title {
	display: block;
	font-size: 32rpx;
	font-weight: 600;
	color: #111827;
	margin-bottom: 12rpx;
}

.form-card__desc {
	display: block;
	font-size: 26rpx;
	color: #6b7280;
	line-height: 1.5;
}

.form-card__label {
	display: block;
	font-size: 28rpx;
	font-weight: 500;
	color: #111827;
	margin-bottom: 24rpx;
	user-select: none;
}

.form-card__input-wrap {
	width: 100%;
	position: relative;
}

.form-card__input {
	width: 100%;
	height: 88rpx;
	padding: 0 32rpx;
	border: 2rpx solid #e5e7eb;
	border-radius: 24rpx;
	font-size: 28rpx;
	color: #111827;
	box-sizing: border-box;
	background-color: #ffffff;
	outline: none;
	-webkit-appearance: none;
	appearance: none;
}

.form-card__input:focus {
	border-color: #FF6B35;
	box-shadow: 0 0 0 4rpx rgba(255, 107, 53, 0.15);
}

.form-card__placeholder {
	color: #9ca3af;
	font-size: 28rpx;
}

.submit-bar {
	position: fixed;
	bottom: 0;
	left: 0;
	right: 0;
	background-color: #ffffff;
	padding: 24rpx 32rpx;
	padding-bottom: calc(24rpx + env(safe-area-inset-bottom));
	border-top: 2rpx solid #f3f4f6;
	box-shadow: 0 -4rpx 16rpx rgba(0, 0, 0, 0.04);
}

.submit-btn {
	width: 100%;
	padding: 24rpx 0;
	border-radius: 24rpx;
	text-align: center;
	transition: all 0.2s ease;
}

.submit-btn--active {
	background: linear-gradient(135deg, #FF6B35 0%, #FF9F67 100%);
	box-shadow: 0 8rpx 24rpx rgba(255, 107, 53, 0.4);
}

.submit-btn--active:active {
	transform: scale(0.97);
}

.submit-btn--disabled {
	background-color: #d1d5db;
}

.submit-btn__text {
	font-size: 32rpx;
	font-weight: 500;
	color: #ffffff;
}
</style>
