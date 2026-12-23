<!-- src/frontend/app/src/components/survey/QChoice.vue -->
<!-- 中性按钮渲染器：multi=false 单选（SINGLE 3+），multi=true 多选（MULTIPLE） -->
<template>
  <view class="choice">
    <button
      v-for="opt in options"
      :key="opt.value"
      class="choice-btn"
      :class="{ 'choice-btn--active': isActive(opt.value) }"
      @tap="toggle(opt.value)"
    >
      <text class="choice-btn__text">{{ opt.label }}</text>
    </button>
    <!-- 多选数量提示（minSelect/maxSelect 来自 config，前端自读） -->
    <text v-if="multi && hint" class="choice-hint">{{ hint }}</text>
  </view>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { SurveyItem, SurveyOption } from '@/types/survey'
import { parseItemOptions, parseItemConfig } from '@/utils/survey'

// multi 区分单选/多选；modelValue 单选=string，多选=string[]
const props = defineProps<{ item: SurveyItem; modelValue?: string | string[]; multi?: boolean; disabled?: boolean }>()
const emit = defineEmits<{ (e: 'update:modelValue', v: string | string[]): void }>()

const options = computed<SurveyOption[]>(() => parseItemOptions(props.item))
const config = computed(() => parseItemConfig(props.item))

// 多选数量提示文案
const hint = computed(() => {
  if (!props.multi) return ''
  const min = config.value.minSelect
  const max = config.value.maxSelect
  if (min && max) return `请选择 ${min}-${max} 项`
  if (max) return `最多选择 ${max} 项`
  if (min) return `至少选择 ${min} 项`
  return ''
})

// 当前选中态判定
function isActive(value: string): boolean {
  // 多选：数组包含；单选：严格相等
  if (props.multi) return Array.isArray(props.modelValue) && props.modelValue.includes(value)
  return props.modelValue === value
}

// 单选点即选；多选 toggle（受 maxSelect 上界约束）
function toggle(value: string) {
  if (props.disabled) return
  // 单选直接 emit
  if (!props.multi) {
    emit('update:modelValue', value)
    return
  }
  // 多选：复制当前数组做增删
  const arr = Array.isArray(props.modelValue) ? [...props.modelValue] : []
  const idx = arr.indexOf(value)
  if (idx >= 0) {
    // 已选 → 移除
    arr.splice(idx, 1)
  } else {
    // 超过 maxSelect 不再允许新增（UI 层拦截，最终校验在 survey.vue）
    const max = config.value.maxSelect
    if (max && arr.length >= max) {
      uni.showToast({ title: `最多选择 ${max} 项`, icon: 'none' })
      return
    }
    arr.push(value)
  }
  emit('update:modelValue', arr)
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.choice {
  display: flex;
  flex-direction: column;
  gap: 20rpx;
}
.choice-btn {
  min-height: 120rpx;
  border-radius: 24rpx;
  font-size: 34rpx;
  font-weight: 500;
  background: $neutral-bg;
  color: $neutral-color;
  border: 2rpx solid $neutral-border;
}
.choice-btn::after {
  border: none;
}
.choice-btn--active {
  background: $orange-primary;
  color: #fff;
  border-color: $orange-primary;
}
.choice-hint {
  font-size: 24rpx;
  color: #9ca3af;
  margin-top: 8rpx;
}
</style>
