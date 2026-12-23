<template>
	<view class="page-header" :class="variantClass">
		<view class="nav-bar">
			<view v-if="showBack" class="nav-bar__back" @click="handleBack">
				<view class="nav-bar__back-icon">‹</view>
			</view>
			<view v-else class="nav-bar__placeholder"></view>
			<view class="nav-bar__title">{{ title }}</view>
			<view class="nav-bar__right">
				<slot name="right"></slot>
			</view>
		</view>
	</view>
</template>

<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(defineProps<{
	title?: string
	variant?: 'orange' | 'light'
	showBack?: boolean
}>(), {
	title: '',
	variant: 'orange',
	showBack: true,
})

defineEmits<{
	(e: 'back'): void
}>()

const variantClass = computed(() => `page-header--${props.variant}`)

function handleBack() {
	uni.navigateBack({
		delta: 1,
		fail() {
			// 无历史记录时回退到首页
			uni.reLaunch({ url: '/pages/home/home' })
		},
	})
}
</script>

<style scoped>
.page-header {
	width: 100%;
}

.page-header--orange {
	background: linear-gradient(135deg, #FF6B35 0%, #FF9F67 100%);
	color: #ffffff;
}

.page-header--light {
	background-color: #ffffff;
	color: #111827;
	border-bottom: 1rpx solid #f3f4f6;
}

.nav-bar {
	display: flex;
	align-items: center;
	height: 88rpx;
	padding: 0 16rpx;
}

.nav-bar__back {
	width: 80rpx;
	height: 80rpx;
	display: flex;
	align-items: center;
	justify-content: center;
	border-radius: 50%;
}

.nav-bar__back:active {
	background-color: rgba(0, 0, 0, 0.05);
}

.nav-bar__back-icon {
	font-size: 52rpx;
	font-weight: bold;
	line-height: 1;
}

.nav-bar__placeholder {
	width: 80rpx;
}

.nav-bar__title {
	flex: 1;
	text-align: center;
	font-size: 34rpx;
	font-weight: 500;
}

.nav-bar__right {
	min-width: 80rpx;
	display: flex;
	justify-content: center;
}
</style>
