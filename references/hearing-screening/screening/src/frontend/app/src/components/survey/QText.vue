<!-- src/frontend/app/src/components/survey/QText.vue -->
<!-- TEXT 输入渲染器（minLen/maxLen 字数校验） -->
<template>
  <view class="qtext">
    <input
      class="qtext-input"
      :value="modelValue"
      :placeholder="placeholder"
      :maxlength="maxLen"
      @input="onInput"
    />
    <text v-if="hint" class="qtext-hint">{{ hint }}</text>
  </view>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { SurveyItem } from '@/types/survey'
import { parseItemConfig } from '@/utils/survey'

const props = defineProps<{ item: SurveyItem; modelValue?: string; disabled?: boolean }>()
const emit = defineEmits<{ (e: 'update:modelValue', v: string): void }>()

const config = computed(() => parseItemConfig(props.item))
// 字数上下界（前端 drawer 默认 maxLen 200，上界 ≤2000）
const maxLen = computed(() => config.value.maxLen || 200)
const minLen = computed(() => config.value.minLen || 0)
const placeholder = computed(() => `请输入${props.item.title}`)
// 字数提示文案
const hint = computed(() => (minLen.value ? `至少 ${minLen.value} 字，最多 ${maxLen.value} 字` : `最多 ${maxLen.value} 字`))

function onInput(e: any) {
  emit('update:modelValue', e.detail.value || '')
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.qtext-input {
  width: 100%;
  /* 微信原生 input 默认盒高 1.4em 且不随 padding 撑高，叠加全局 border-box 后
     垂直 padding 会把内容区挤成负高度导致文字/placeholder 上下裁切——
     必须给显式高度，垂直居中交给固定高度，padding 只留水平向 */
  height: 112rpx;
  padding: 0 32rpx;
  font-size: 36rpx;
  border: 3rpx solid #e5e7eb;
  border-radius: 24rpx;
}
.qtext-input:focus {
  border-color: $orange-primary;
}
.qtext-hint {
  display: block;
  font-size: 24rpx;
  color: #9ca3af;
  margin-top: 16rpx;
}
</style>
