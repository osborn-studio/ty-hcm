<template>
  <view v-if="visible" class="toast-wrapper">
    <view :class="['toast-container', bgColorClass]">
      <text v-if="type === 'success'" class="toast-icon">✅</text>
      <text v-else-if="type === 'error'" class="toast-icon">❌</text>
      <text v-else class="toast-icon">ℹ️</text>

      <text :class="['toast-message', textColorClass]">{{ message }}</text>

      <view class="toast-close" @tap="handleClose">
        <text class="toast-close-icon">&#10005;</text>
      </view>
    </view>
  </view>
</template>

<script setup lang="ts">
import { watch, computed, onUnmounted } from 'vue'

interface Props {
  visible: boolean
  message: string
  type?: 'success' | 'error' | 'info'
  duration?: number
}

const props = withDefaults(defineProps<Props>(), {
  type: 'info',
  duration: 3000,
})

const emit = defineEmits<{
  (e: 'close'): void
}>()

let timer: ReturnType<typeof setTimeout> | null = null

watch(() => props.visible, (newVal) => {
  if (newVal) {
    if (timer) clearTimeout(timer)
    timer = setTimeout(() => {
      emit('close')
    }, props.duration)
  } else {
    if (timer) {
      clearTimeout(timer)
      timer = null
    }
  }
}, { immediate: true })

const bgColorClass = computed(() => {
  switch (props.type) {
    case 'success': return 'toast-bg-success'
    case 'error': return 'toast-bg-error'
    case 'info': return 'toast-bg-info'
    default: return 'toast-bg-info'
  }
})

const textColorClass = computed(() => {
  switch (props.type) {
    case 'success': return 'toast-text-success'
    case 'error': return 'toast-text-error'
    case 'info': return 'toast-text-info'
    default: return 'toast-text-info'
  }
})

function handleClose() {
  emit('close')
}

onUnmounted(() => {
  if (timer) {
    clearTimeout(timer)
    timer = null
  }
})
</script>

<style scoped>
.toast-wrapper {
  position: fixed;
  top: 32rpx;
  left: 50%;
  transform: translateX(-50%);
  z-index: 100;
  width: 90%;
  max-width: 598rpx;
  animation: slide-down 0.3s ease-out;
}

@keyframes slide-down {
  from { transform: translateX(-50%) translateY(-100%); opacity: 0; }
  to { transform: translateX(-50%) translateY(0); opacity: 1; }
}

.toast-container {
  border: 1px solid;
  border-radius: 32rpx;
  padding: 32rpx;
  box-shadow: 0 10rpx 15rpx -3rpx rgba(0, 0, 0, 0.1);
  display: flex;
  align-items: center;
  gap: 24rpx;
}

.toast-bg-success {
  background-color: #f0fdf4;
  border-color: #bbf7d0;
}

.toast-bg-error {
  background-color: #fef2f2;
  border-color: #fecaca;
}

.toast-bg-info {
  background-color: #eff6ff;
  border-color: #bfdbfe;
}

.toast-icon {
  font-size: 40rpx;
  line-height: 1;
  flex-shrink: 0;
}

.toast-message {
  flex: 1;
  font-size: 28rpx;
  font-weight: 500;
  line-height: 1.5;
}

.toast-text-success {
  color: #14532d;
}

.toast-text-error {
  color: #7f1d1d;
}

.toast-text-info {
  color: #1e3a5f;
}

.toast-close {
  flex-shrink: 0;
  padding: 8rpx;
}

.toast-close-icon {
  font-size: 28rpx;
  color: #9ca3af;
}

.toast-close:active .toast-close-icon {
  color: #4b5563;
}
</style>
