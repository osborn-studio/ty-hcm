<template>
	<view class="home-page">
		<PageHeader :show-back="false" variant="orange">
			<template #right>
				<view class="home-header__logout" @click="handleLogout">
					<view class="home-header__logout-text">退出</view>
				</view>
			</template>
		</PageHeader>

		<scroll-view scroll-y class="home-scroll">
			<!-- 欢迎区域 -->
			<view class="home-welcome">
				<view class="home-welcome__avatar">
					<view class="home-welcome__avatar-text">👤</view>
				</view>
				<view class="home-welcome__info">
					<view class="home-welcome__title">欢迎，{{ userStore.displayName }}</view>
					<view class="home-welcome__subtitle">{{ userStore.currentStoreName || '门店核销系统' }}</view>
				</view>
			</view>

			<!-- 内容区 -->
			<view class="home-content">
				<!-- 今日核销统计 -->
				<view class="home-stats-card">
					<view class="home-stats-card__header">
						<view class="home-stats-card__label">今日核销</view>
						<view class="home-stats-card__badge">实时更新</view>
					</view>
					<view class="home-stats-card__value">{{ todayCount }}</view>
					<view class="home-stats-card__desc">今日已核销人数</view>
				</view>

				<!-- 扫码核销入口 -->
				<view class="home-action-card" @click="goScan">
					<view class="home-action-card__icon">
						<view class="home-action-card__icon-text">📷</view>
					</view>
					<view class="home-action-card__content">
						<view class="home-action-card__title">扫码核销</view>
						<view class="home-action-card__desc">扫描受试者核销二维码</view>
					</view>
					<view class="home-action-card__arrow">›</view>
				</view>

				<!-- 优惠券核销入口（CV-02） -->
				<view class="home-action-card" @click="goScanCoupon">
					<view class="home-action-card__icon">
						<view class="home-action-card__icon-text">🎟️</view>
					</view>
					<view class="home-action-card__content">
						<view class="home-action-card__title">优惠券核销</view>
						<view class="home-action-card__desc">扫描顾客出示的优惠券</view>
					</view>
					<view class="home-action-card__arrow">›</view>
				</view>

				<!-- 核销记录入口 -->
				<view class="home-action-card home-action-card--blue" @click="goRecords">
					<view class="home-action-card__icon home-action-card__icon--blue">
						<view class="home-action-card__icon-text">📋</view>
					</view>
					<view class="home-action-card__content">
						<view class="home-action-card__title">核销记录</view>
						<view class="home-action-card__desc">查看所有核销记录详情</view>
					</view>
					<view class="home-action-card__arrow">›</view>
				</view>
			</view>
		</scroll-view>
	</view>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import PageHeader from '@/components/PageHeader.vue'
import { useUserStore } from '@/stores/user'
import { listRecords } from '@/api/verification'

const userStore = useUserStore()
const todayCount = ref(0)

onMounted(() => {
	// 恢复店员信息
	userStore.restoreStaffInfo()

	// 检查登录状态
	if (!userStore.isLoggedIn) {
		uni.reLaunch({ url: '/pages/login/login' })
		return
	}

	// 加载今日核销数
	loadTodayCount()
})

async function loadTodayCount() {
	try {
		const res = await listRecords({
			page: 1,
			pageSize: 1,
		})
		todayCount.value = (res.data as any)?.total || 0
	} catch {
		todayCount.value = 0
	}
}

function goScan() {
	uni.navigateTo({ url: '/pages/scan/scan' })
}

function goScanCoupon() {
	uni.navigateTo({ url: '/pages/scan-coupon/scan-coupon' })
}

function goRecords() {
	uni.navigateTo({ url: '/pages/records/records' })
}

function handleLogout() {
	uni.showModal({
		title: '提示',
		content: '确定要退出登录吗？',
		success: (res) => {
			if (res.confirm) {
				userStore.logout()
				uni.reLaunch({ url: '/pages/login/login' })
			}
		},
	})
}
</script>

<style scoped>
.home-page {
	display: flex;
	flex-direction: column;
	height: 100vh;
	background-color: #f8f9fb;
}

.home-scroll {
	flex: 1;
	overflow: hidden;
}

.home-header__logout {
	padding: 8rpx 24rpx;
	background-color: rgba(255, 255, 255, 0.2);
	border-radius: 16rpx;
}

.home-header__logout-text {
	font-size: 24rpx;
	color: #ffffff;
}

.home-welcome {
	background: linear-gradient(135deg, #FF6B35 0%, #FF9F67 100%);
	padding: 32rpx 32rpx 96rpx;
	display: flex;
	align-items: center;
	gap: 24rpx;
}

.home-welcome__avatar {
	width: 112rpx;
	height: 112rpx;
	border-radius: 50%;
	background-color: rgba(255, 255, 255, 0.2);
	border: 4rpx solid rgba(255, 255, 255, 0.5);
	display: flex;
	align-items: center;
	justify-content: center;
}

.home-welcome__avatar-text {
	font-size: 64rpx;
}

.home-welcome__info {
	flex: 1;
}

.home-welcome__title {
	font-size: 40rpx;
	font-weight: bold;
	color: #ffffff;
	margin-bottom: 8rpx;
}

.home-welcome__subtitle {
	font-size: 24rpx;
	color: rgba(255, 255, 255, 0.8);
}

.home-content {
	padding: 0 32rpx 160rpx;
	margin-top: -64rpx;
}

.home-stats-card {
	background-color: #ffffff;
	border-radius: 48rpx;
	padding: 48rpx;
	box-shadow: 0 4rpx 16rpx rgba(0, 0, 0, 0.05);
	border: 2rpx solid #ffedd5;
	display: flex;
	flex-direction: column;
	align-items: center;
	margin-bottom: 32rpx;
}

.home-stats-card__header {
	width: 100%;
	display: flex;
	justify-content: space-between;
	align-items: center;
	margin-bottom: 24rpx;
}

.home-stats-card__label {
	font-size: 28rpx;
	color: #6b7280;
	font-weight: 500;
}

.home-stats-card__badge {
	font-size: 20rpx;
	color: #FF6B35;
	background-color: #fff5f2;
	padding: 4rpx 16rpx;
	border-radius: 16rpx;
}

.home-stats-card__value {
	font-size: 128rpx;
	font-weight: bold;
	color: #FF6B35;
	line-height: 1;
	margin-bottom: 16rpx;
}

.home-stats-card__desc {
	font-size: 28rpx;
	color: #9ca3af;
}

.home-action-card {
	background-color: #ffffff;
	border-radius: 32rpx;
	padding: 32rpx;
	box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.03);
	display: flex;
	align-items: center;
	gap: 24rpx;
	margin-bottom: 24rpx;
}

.home-action-card:active {
	transform: scale(0.98);
}

.home-action-card__icon {
	width: 128rpx;
	height: 128rpx;
	border-radius: 32rpx;
	background-color: #fff5f2;
	display: flex;
	align-items: center;
	justify-content: center;
}

.home-action-card__icon--blue {
	background-color: #eff6ff;
}

.home-action-card__icon-text {
	font-size: 64rpx;
}

.home-action-card__content {
	flex: 1;
}

.home-action-card__title {
	font-size: 32rpx;
	font-weight: bold;
	color: #111827;
	margin-bottom: 8rpx;
}

.home-action-card__desc {
	font-size: 24rpx;
	color: #9ca3af;
}

.home-action-card__arrow {
	font-size: 48rpx;
	color: #d1d5db;
}
</style>
