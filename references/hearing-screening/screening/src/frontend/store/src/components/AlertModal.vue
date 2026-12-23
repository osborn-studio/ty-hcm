<template>
	<view v-if="visible" class="alert-modal" @tap.self="handleClose">
		<view class="alert-modal__content" :class="typeClass">
			<view class="alert-modal__icon">
				<text class="alert-modal__icon-text">{{ iconText }}</text>
			</view>
			<text class="alert-modal__message">{{ message }}</text>
			<view class="alert-modal__btn" @tap="handleClose">
				<text class="alert-modal__btn-text">确定</text>
			</view>
		</view>
	</view>
</template>

<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(defineProps<{
	visible: boolean
	message: string
	type?: 'success' | 'error' | 'info'
}>(), {
	type: 'info',
})

const emit = defineEmits<{
	(e: 'close'): void
}>()

const typeClass = computed(() => `alert-modal__content--${props.type}`)

const iconText = computed(() => {
	switch (props.type) {
		case 'success': return '✓'
		case 'error': return '✕'
		default: return 'ℹ'
	}
})

function handleClose() {
	emit('close')
}
</script>

<style scoped>
.alert-modal {
	position: fixed;
	top: 0;
	left: 0;
	right: 0;
	bottom: 0;
	background-color: rgba(0, 0, 0, 0.5);
	display: flex;
	align-items: center;
	justify-content: center;
	z-index: 9999;
}

.alert-modal__content {
	width: 560rpx;
	background-color: #ffffff;
	border-radius: 32rpx;
	padding: 64rpx 48rpx 48rpx;
	display: flex;
	flex-direction: column;
	align-items: center;
}

.alert-modal__content--success .alert-modal__icon {
	background-color: #d1fae5;
	color: #059669;
}

.alert-modal__content--error .alert-modal__icon {
	background-color: #fee2e2;
	color: #dc2626;
}

.alert-modal__content--info .alert-modal__icon {
	background-color: #ffedd5;
	color: #FF6B35;
}

.alert-modal__icon {
	width: 96rpx;
	height: 96rpx;
	border-radius: 50%;
	display: flex;
	align-items: center;
	justify-content: center;
	margin-bottom: 32rpx;
}

.alert-modal__icon-text {
	font-size: 48rpx;
	font-weight: bold;
}

.alert-modal__message {
	font-size: 30rpx;
	color: #374151;
	text-align: center;
	line-height: 1.5;
	margin-bottom: 48rpx;
}

.alert-modal__btn {
	width: 100%;
	padding: 24rpx 0;
	background: linear-gradient(135deg, #FF6B35 0%, #FF9F67 100%);
	border-radius: 24rpx;
	text-align: center;
}

.alert-modal__btn:active {
	transform: scale(0.97);
}

.alert-modal__btn-text {
	font-size: 30rpx;
	font-weight: 500;
	color: #ffffff;
}
</style>
