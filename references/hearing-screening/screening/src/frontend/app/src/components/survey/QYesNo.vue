<!-- src/frontend/app/src/components/survey/QYesNo.vue -->
<!-- SINGLE 双选项渲染器（橙是 + 绿否，原型 survey.html yesno） -->
<template>
  <view class="yesno">
    <button
      v-for="opt in options"
      :key="opt.value"
      :class="[
        'yesno-btn',
        isYes(opt) ? 'yesno-btn--yes' : 'yesno-btn--no',
        modelValue === opt.value ? 'yesno-btn--active' : '',
      ]"
      @tap="pick(opt.value)"
    >
      <text class="yesno-btn__text">{{ opt.label }}</text>
    </button>
  </view>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { SurveyItem, SurveyOption } from '@/types/survey'
import { parseItemOptions } from '@/utils/survey'

// 公共渲染器契约：item/modelValue/disabled，emit update:modelValue（原生作答未编码）
const props = defineProps<{ item: SurveyItem; modelValue?: string; disabled?: boolean }>()
const emit = defineEmits<{ (e: 'update:modelValue', v: string): void }>()

// 解析选项（脱敏，仅 label/value）
const options = computed<SurveyOption[]>(() => parseItemOptions(props.item))

// 判定是否「是」选项（label/value 含 是/yes → 橙；否则绿）
function isYes(opt: SurveyOption): boolean {
  return /是|yes/i.test(opt.label || opt.value)
}

function pick(value: string) {
  // 禁用态不响应
  if (props.disabled) return
  // 本期点即选，不取消（配合必答校验）
  emit('update:modelValue', value)
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.yesno {
  display: flex;
  flex-direction: column;
  gap: 24rpx;
}
.yesno-btn {
  min-height: 144rpx;
  border-radius: 24rpx;
  font-size: 44rpx;
  font-weight: bold;
  border: 3rpx solid;
  display: flex;
  align-items: center;
  justify-content: center;
}
.yesno-btn::after {
  border: none;
}
.yesno-btn--yes {
  background: $yes-bg;
  color: $yes-color;
  border-color: $yes-border;
}
.yesno-btn--no {
  background: $no-bg;
  color: $no-color;
  border-color: $no-border;
}
.yesno-btn--yes.yesno-btn--active {
  background: $yes-active-bg;
  color: #fff;
  border-color: $yes-active-bg;
}
.yesno-btn--no.yesno-btn--active {
  background: $no-active-bg;
  color: #fff;
  border-color: $no-active-bg;
}
</style>
