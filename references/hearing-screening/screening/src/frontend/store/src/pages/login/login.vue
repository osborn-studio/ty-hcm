<template>
	<view class="login-page">
		<view class="login-body">
			<!-- Title -->
			<view class="login-title-section">
				<view class="login-title">门店核销系统</view>
				<view class="login-subtitle">欢迎使用</view>
			</view>

			<!-- Login form -->
			<view class="login-card">
				<view class="login-card__icon">
					<view class="login-card__icon-text">👤</view>
				</view>
				<view class="login-card__title">店员登录</view>
				<view class="login-card__desc">请使用工作人员账号登录</view>

				<!-- Username -->
				<view class="login-field">
					<view class="login-field__label">账号</view>
					<view class="login-field__input-wrap">
						<input
							type="text"
							v-model="username"
							placeholder="请输入工作账号"
							class="login-field__input"
							placeholder-class="login-field__placeholder"
							:disabled="loading"
						/>
					</view>
				</view>

				<!-- Password -->
				<view class="login-field">
					<view class="login-field__label">密码</view>
					<view class="login-field__input-wrap">
						<input
							type="password"
							v-model="password"
							placeholder="请输入登录密码"
							class="login-field__input"
							placeholder-class="login-field__placeholder"
							:disabled="loading"
						/>
					</view>
				</view>

				<!-- Login button -->
				<view
					class="login-submit"
					:class="isFormValid && !loading ? 'login-submit--active' : 'login-submit--disabled'"
					@click="handleLogin"
				>
					<view class="login-submit__text">{{ loading ? '登录中...' : '立即登录' }}</view>
				</view>
			</view>

			<!-- Agreement -->
			<view class="login-agreement">
				<view class="login-agreement__text">登录即表示同意</view>
				<view class="login-agreement__links">
					<view class="login-agreement__link">《用户协议》</view>
					<view class="login-agreement__text">和</view>
					<view class="login-agreement__link">《隐私政策》</view>
				</view>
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
import { ref, computed, onMounted } from 'vue'
import { useUserStore } from '@/stores/user'
import { storeLogin } from '@/api/auth'
import AlertModal from '@/components/AlertModal.vue'

const userStore = useUserStore()

const username = ref('')
const password = ref('')
const loading = ref(false)

const alertShow = ref(false)
const alertMessage = ref('')
const alertType = ref<'success' | 'error' | 'info'>('info')

function showAlert(message: string, type: 'success' | 'error' | 'info' = 'info') {
	alertMessage.value = message
	alertType.value = type
	alertShow.value = true
}

const isFormValid = computed(() => username.value.length > 0 && password.value.length > 0)

onMounted(() => {
	// 已登录且不需要改密则跳首页
	if (userStore.isLoggedIn && !userStore.mustChangePassword) {
		uni.reLaunch({ url: '/pages/home/home' })
	} else if (userStore.isLoggedIn && userStore.mustChangePassword) {
		uni.redirectTo({ url: '/pages/login/change-password' })
	}
})

async function handleLogin() {
	if (!isFormValid.value || loading.value) return
	loading.value = true

	try {
		const res = await storeLogin({
			username: username.value,
			password: password.value,
		})

		const responseData = res.data || res

		// 登录成功，存储用户信息
		const staffInfo = responseData.staffInfo || {}
		userStore.login({
			accessToken: responseData.accessToken || '',
			refreshToken: responseData.refreshToken || '',
			staffInfo: {
				id: staffInfo.id || 0,
				name: staffInfo.name || username.value,
				username: username.value,
				phone: staffInfo.phone || '',
				storeId: staffInfo.storeId || 0,
				storeName: staffInfo.storeName || '',
				role: 'store_staff',
			},
			mustChangePassword: responseData.mustChangePassword || false,
		})

		// 首次登录需要改密
		if (responseData.mustChangePassword) {
			uni.redirectTo({ url: '/pages/login/change-password' })
		} else {
			uni.redirectTo({ url: '/pages/home/home' })
		}
	} catch (e: any) {
		const msg = e?.message || e?.msg || '登录失败，请重试'
		showAlert(msg, 'error')
	} finally {
		loading.value = false
	}
}
</script>

<style scoped>
.login-page {
	min-height: 100vh;
	display: flex;
	flex-direction: column;
	background: linear-gradient(135deg, #FF6B35 0%, #FF9F67 100%);
	padding: 80rpx 32rpx 0;
}

.login-body {
	flex: 1;
}

.login-title-section {
	margin-bottom: 64rpx;
}

.login-title {
	display: block;
	font-size: 60rpx;
	font-weight: bold;
	color: #ffffff;
	margin-bottom: 16rpx;
}

.login-subtitle {
	display: block;
	font-size: 28rpx;
	color: rgba(255, 255, 255, 0.8);
}

.login-card {
	background-color: #ffffff;
	border-radius: 32rpx;
	padding: 48rpx;
	margin-bottom: 48rpx;
	box-shadow: 0 8rpx 32rpx rgba(0, 0, 0, 0.08);
	display: flex;
	flex-direction: column;
}

.login-card__icon {
	width: 128rpx;
	height: 128rpx;
	background-color: #FFF5F2;
	border-radius: 32rpx;
	display: flex;
	align-items: center;
	justify-content: center;
	margin: 0 auto 24rpx;
}

.login-card__icon-text {
	font-size: 64rpx;
	line-height: 1;
}

.login-card__title {
	display: block;
	font-size: 36rpx;
	font-weight: bold;
	color: #111827;
	margin-bottom: 12rpx;
	text-align: center;
}

.login-card__desc {
	display: block;
	font-size: 26rpx;
	color: #6b7280;
	margin-bottom: 48rpx;
	text-align: center;
}

.login-field {
	width: 100%;
	margin-bottom: 32rpx;
}

.login-field:last-of-type {
	margin-bottom: 48rpx;
}

.login-field__label {
	display: block;
	font-size: 28rpx;
	font-weight: 500;
	color: #374151;
	margin-bottom: 16rpx;
	user-select: none;
}

.login-field__input-wrap {
	width: 100%;
	position: relative;
}

.login-field__input {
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

.login-field__input:focus {
	border-color: #FF6B35;
	box-shadow: 0 0 0 4rpx rgba(255, 107, 53, 0.15);
}

.login-field__placeholder {
	color: #9ca3af;
	font-size: 28rpx;
}

.login-submit {
	width: 100%;
	padding: 24rpx 0;
	border-radius: 24rpx;
	text-align: center;
	transition: all 0.2s ease;
}

.login-submit--active {
	background: linear-gradient(135deg, #FF6B35 0%, #FF9F67 100%);
	box-shadow: 0 8rpx 24rpx rgba(255, 107, 53, 0.4);
}

.login-submit--active:active {
	transform: scale(0.97);
}

.login-submit--disabled {
	background-color: #d1d5db;
}

.login-submit__text {
	font-size: 32rpx;
	font-weight: 500;
	color: #ffffff;
}

.login-agreement {
	margin-top: 48rpx;
	text-align: center;
}

.login-agreement__text {
	font-size: 24rpx;
	color: rgba(255, 255, 255, 0.6);
}

.login-agreement__links {
	margin-top: 8rpx;
	display: flex;
	justify-content: center;
	gap: 8rpx;
}

.login-agreement__link {
	font-size: 24rpx;
	color: rgba(255, 255, 255, 0.6);
	text-decoration: underline;
}
</style>
