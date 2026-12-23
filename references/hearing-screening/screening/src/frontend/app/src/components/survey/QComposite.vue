<!-- src/frontend/app/src/components/survey/QComposite.vue -->
<!-- COMPOSITE：无顶层 options，输入在 config.fields[]，答案 {fieldKey:value} map（契约 F8） -->
<template>
  <view class="composite">
    <view v-for="field in fields" :key="field.key" class="composite-field">
      <text class="composite-field__name">{{ field.name }}</text>
      <!-- select 字段：中性按钮单选 -->
      <view v-if="field.type === 'select'" class="composite-field__opts">
        <button
          v-for="opt in field.options || []"
          :key="opt.value"
          class="composite-opt"
          :class="{ 'composite-opt--active': valueMap[field.key] === opt.value }"
          @tap="pick(field.key, opt.value)"
        >
          <text>{{ opt.label }}</text>
        </button>
      </view>
      <!-- text 字段：输入框 -->
      <input
        v-else-if="field.type === 'text'"
        class="composite-input"
        :value="valueMap[field.key]"
        :placeholder="`请输入${field.name}`"
        @input="onText(field.key, $event)"
      />
      <!-- image 字段：本期预留 -->
      <text v-else class="composite-reserved">（图片字段暂不支持）</text>
    </view>
  </view>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { SurveyItem, CompositeField } from '@/types/survey'
import { parseItemConfig } from '@/utils/survey'

// modelValue = {fieldKey: value} map
const props = defineProps<{ item: SurveyItem; modelValue?: Record<string, string>; disabled?: boolean }>()
const emit = defineEmits<{ (e: 'update:modelValue', v: Record<string, string>): void }>()

// config.fields[]（{key,name,type,options?}）
const fields = computed<CompositeField[]>(() => parseItemConfig(props.item).fields || [])
const valueMap = computed(() => props.modelValue || {})

// 合并 patch 后 emit 新 map
function emitMap(patch: Record<string, string>) {
  emit('update:modelValue', { ...valueMap.value, ...patch })
}
function pick(key: string, value: string) {
  if (props.disabled) return
  emitMap({ [key]: value })
}
function onText(key: string, e: any) {
  emitMap({ [key]: e.detail.value || '' })
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.composite {
  display: flex;
  flex-direction: column;
  gap: 32rpx;
}
.composite-field__name {
  display: block;
  font-size: 30rpx;
  color: #374151;
  margin-bottom: 16rpx;
}
.composite-field__opts {
  display: flex;
  flex-direction: column;
  gap: 16rpx;
}
.composite-opt {
  min-height: 96rpx;
  border-radius: 20rpx;
  background: $neutral-bg;
  color: $neutral-color;
  border: 2rpx solid $neutral-border;
  font-size: 32rpx;
}
.composite-opt::after {
  border: none;
}
.composite-opt--active {
  background: $orange-primary;
  color: #fff;
  border-color: $orange-primary;
}
.composite-input {
  width: 100%;
  /* 同 QText：微信原生 input 盒高固定 1.4em + 全局 border-box，垂直 padding 会裁切文字，
     显式高度与 .composite-opt 的 min-height 96rpx 视觉对齐 */
  height: 96rpx;
  padding: 0 24rpx;
  font-size: 32rpx;
  border: 3rpx solid #e5e7eb;
  border-radius: 20rpx;
}
.composite-reserved {
  font-size: 26rpx;
  color: #9ca3af;
}
</style>
