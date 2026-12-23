<!-- src/frontend/app/src/components/chart/AudiogramChart.vue -->
<!-- 听力图组件：与管理端 AudiogramChart 保持同一套绘图策略 -->
<!-- （八类符号/无应答箭头/分段连线/掩蔽行），双面板上下排列适配手机宽度 -->
<template>
  <view class="audiogram-chart">
    <view v-if="!hasData" class="audiogram-empty">
      <text class="audiogram-empty__text">暂无听力检测数据</text>
    </view>
    <view v-else>
      <text class="audiogram-title">纯音听力图</text>

      <!-- 右耳面板 -->
      <view class="audiogram-panel">
        <text class="audiogram-panel__title audiogram-panel__title--right">右耳</text>
        <canvas
          canvas-id="rightEarCanvas"
          class="audiogram-canvas"
          :style="{ width: canvasWidth + 'px', height: canvasHeight + 'px' }"
        ></canvas>
        <view
          v-for="row in rightMaskRows"
          :key="'r-' + row.conduction"
          class="mask-row mask-row--right"
        >
          <text class="mask-label">{{ row.conduction === 'bone' ? '骨导掩蔽' : '气导掩蔽' }}</text>
          <view class="mask-values">
            <view class="mask-line" :style="maskLineStyle(row)"></view>
            <view
              v-for="(freq, index) in frequencies"
              :key="freq"
              class="mask-value"
            >
              <text v-if="maskValue(row, freq) !== undefined" class="mask-value__text">
                {{ maskValue(row, freq) }}
              </text>
            </view>
          </view>
        </view>
      </view>

      <!-- 左耳面板 -->
      <view class="audiogram-panel">
        <text class="audiogram-panel__title audiogram-panel__title--left">左耳</text>
        <canvas
          canvas-id="leftEarCanvas"
          class="audiogram-canvas"
          :style="{ width: canvasWidth + 'px', height: canvasHeight + 'px' }"
        ></canvas>
        <view
          v-for="row in leftMaskRows"
          :key="'l-' + row.conduction"
          class="mask-row mask-row--left"
        >
          <text class="mask-label">{{ row.conduction === 'bone' ? '骨导掩蔽' : '气导掩蔽' }}</text>
          <view class="mask-values">
            <view class="mask-line" :style="maskLineStyle(row)"></view>
            <view
              v-for="(freq, index) in frequencies"
              :key="freq"
              class="mask-value"
            >
              <text v-if="maskValue(row, freq) !== undefined" class="mask-value__text">
                {{ maskValue(row, freq) }}
              </text>
            </view>
          </view>
        </view>
      </view>

      <text class="audiogram-hint">向下箭头表示无应答；图下短线与数值表示掩蔽强度</text>
    </view>
  </view>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, getCurrentInstance } from 'vue'
import type { AudiogramCurve } from '@/types/subjects'
import {
  audiogramFrequencies,
  audiogramMaskRows,
  audiogramSegments,
  normalizeStatus,
  splitAudiogramPanels,
} from '@/utils/audiogram'

const props = defineProps<{
  curves: AudiogramCurve[]
}>()

// 自定义组件内的旧版 canvas 必须传组件实例，否则上下文找不到节点（渲染空白）
const instance = getCurrentInstance()

const canvasWidth = ref(320)
const canvasHeight = ref(260)

const hasData = computed(() => !!props.curves && props.curves.length > 0)
const frequencies = computed(() => audiogramFrequencies(props.curves))
const panels = computed(() => splitAudiogramPanels(props.curves))
const rightMaskRows = computed(() => audiogramMaskRows(panels.value.right))
const leftMaskRows = computed(() => audiogramMaskRows(panels.value.left))

// 与管理端一致的坐标范围
const DB_MIN = -10
const DB_MAX = 120
const EAR_COLORS: Record<string, string> = {
  right: '#D32F2F',
  left: '#1D5DB8',
}

// —— 掩蔽行布局（横线覆盖首末有效频率，数值按频率列叠放）——
function maskLineStyle(row: { points: Array<{ freqHz: number }> }): Record<string, string> {
  const n = frequencies.value.length
  const indexes = row.points
    .map((p) => frequencies.value.indexOf(p.freqHz))
    .filter((i) => i >= 0)
  if (indexes.length === 0 || n === 0) return { display: 'none' }
  const start = Math.min(...indexes)
  const end = Math.max(...indexes)
  return {
    left: `${(start / n) * 100}%`,
    width: `${((end - start + 1) / n) * 100}%`,
  }
}

function maskValue(row: { points: Array<{ freqHz: number; maskingDb: number }> }, freq: number) {
  const hit = row.points.find((p) => p.freqHz === freq)
  return hit ? hit.maskingDb : undefined
}

onMounted(() => {
  // 画布宽随屏自适应（页面与卡片左右内边距合计约 64px + 容差）
  try {
    const info = uni.getSystemInfoSync()
    canvasWidth.value = Math.max(280, info.windowWidth - 72)
  } catch {
    canvasWidth.value = 320
  }
  if (hasData.value) {
    drawAll()
  }
})

watch(
  () => props.curves,
  () => {
    if (hasData.value) drawAll()
  },
  { deep: true },
)

function drawAll() {
  drawPanel('rightEarCanvas', 'right', panels.value.right)
  drawPanel('leftEarCanvas', 'left', panels.value.left)
}

/** 坐标映射：X 轴为类别等距（boundaryGap=false，点落在网格线上），Y 轴线性反转 */
function drawPanel(canvasId: string, side: 'left' | 'right', curves: AudiogramCurve[]) {
  const ctx = uni.createCanvasContext(canvasId, instance?.proxy)
  if (!ctx) return

  const W = canvasWidth.value
  const H = canvasHeight.value
  const pad = { top: 14, right: 10, bottom: 30, left: 34 }
  const cw = W - pad.left - pad.right
  const ch = H - pad.top - pad.bottom
  const freqs = frequencies.value
  const color = EAR_COLORS[side]

  const xOf = (freq: number) => {
    const idx = freqs.indexOf(freq)
    if (idx < 0 || freqs.length === 1) return pad.left + cw / 2
    return pad.left + (idx / (freqs.length - 1)) * cw
  }
  const yOf = (db: number) => pad.top + ((db - DB_MIN) / (DB_MAX - DB_MIN)) * ch

  // 背景与网格
  ctx.setFillStyle('#FFFFFF')
  ctx.fillRect(0, 0, W, H)
  ctx.setStrokeStyle('#E5E7EB')
  ctx.setLineWidth(0.5)
  for (const freq of freqs) {
    const x = xOf(freq)
    ctx.beginPath()
    ctx.moveTo(x, pad.top)
    ctx.lineTo(x, pad.top + ch)
    ctx.stroke()
  }
  ctx.setFontSize(7)
  for (let db = DB_MIN; db <= DB_MAX; db += 10) {
    const y = yOf(db)
    ctx.beginPath()
    ctx.moveTo(pad.left, y)
    ctx.lineTo(pad.left + cw, y)
    ctx.stroke()
    // 每 20dB 标一个数，避免手机上过密
    if (db % 20 === 0) {
      ctx.setFillStyle('#6B7280')
      ctx.setTextAlign('right')
      ctx.fillText(String(db), pad.left - 3, y + 2.5)
    }
  }

  // X 轴频率标签与轴名
  ctx.setFontSize(7)
  ctx.setTextAlign('center')
  freqs.forEach((freq) => {
    ctx.setFillStyle('#6B7280')
    ctx.fillText(String(freq), xOf(freq), pad.top + ch + 11)
  })
  ctx.setFontSize(8)
  ctx.setFillStyle('#374151')
  ctx.fillText('频率 (Hz)', pad.left + cw / 2, H - 4)

  // 轴线（耳色，与管理端一致）
  ctx.setStrokeStyle(color)
  ctx.setLineWidth(1)
  ctx.beginPath()
  ctx.moveTo(pad.left, pad.top)
  ctx.lineTo(pad.left, pad.top + ch)
  ctx.lineTo(pad.left + cw, pad.top + ch)
  ctx.stroke()

  for (const curve of curves) {
    if (curve.conduction !== 'air' && curve.conduction !== 'bone') continue
    const conduction = curve.conduction

    // 分段连线（无应答点断开；骨导虚线）
    for (const seg of audiogramSegments(curve.points || [])) {
      ctx.setStrokeStyle(color)
      ctx.setLineWidth(1.6)
      ctx.setLineDash(conduction === 'bone' ? [4, 3] : [])
      ctx.beginPath()
      ctx.moveTo(xOf(seg.from.freqHz), yOf(seg.from.thresholdDb))
      ctx.lineTo(xOf(seg.to.freqHz), yOf(seg.to.thresholdDb))
      ctx.stroke()
    }
    ctx.setLineDash([])

    // 数据点符号（掩蔽与否分别成组，符号体系与管理端一致）
    for (const masked of [false, true]) {
      const pts = (curve.points || []).filter(
        (p) => ((p.maskingDb !== undefined) ? true : false) === masked,
      )
      for (const p of pts) {
        drawSymbol(ctx, side, conduction, masked, xOf(p.freqHz), yOf(p.thresholdDb), color)
      }
    }

    // 无应答箭头（下移约 10px，与管理端 symbolOffset 一致）
    for (const p of curve.points || []) {
      if (normalizeStatus(p) !== 'no_response') continue
      drawNoResponseArrow(ctx, xOf(p.freqHz), yOf(p.thresholdDb) + 10, color)
    }
  }

  ctx.draw()
}

/** 八类符号：气导=圆/叉(掩蔽三角/矩形)，骨导=尖括号(掩蔽方括号)，全部中空描边 */
function drawSymbol(
  ctx: UniApp.CanvasContext,
  side: 'left' | 'right',
  conduction: string,
  masked: boolean,
  x: number,
  y: number,
  color: string,
) {
  ctx.setStrokeStyle(color)
  ctx.setLineWidth(1.8)
  const R = 5.5 // 符号半径（管理端 symbolSize 13 ≈ 半径 6.5，手机略缩）

  const stroke = (draw: () => void) => {
    ctx.beginPath()
    draw()
    ctx.stroke()
  }

  if (conduction === 'air') {
    if (!masked) {
      if (side === 'right') {
        // 右耳气导：空心圆
        stroke(() => ctx.arc(x, y, R, 0, Math.PI * 2))
      } else {
        // 左耳气导：叉
        stroke(() => {
          ctx.moveTo(x - R, y - R)
          ctx.lineTo(x + R, y + R)
          ctx.moveTo(x + R, y - R)
          ctx.lineTo(x - R, y + R)
        })
      }
    } else if (side === 'right') {
      // 右耳气导掩蔽：空心三角
      stroke(() => {
        ctx.moveTo(x, y - R)
        ctx.lineTo(x + R * 0.9, y + R * 0.7)
        ctx.lineTo(x - R * 0.9, y + R * 0.7)
        ctx.closePath()
      })
    } else {
      // 左耳气导掩蔽：空心矩形
      stroke(() => ctx.rect(x - R * 0.85, y - R * 0.85, R * 1.7, R * 1.7))
    }
    return
  }

  // 骨导：尖括号；掩蔽：方括号
  if (!masked) {
    if (side === 'right') {
      // "<" 尖括号
      stroke(() => {
        ctx.moveTo(x + R, y - R)
        ctx.lineTo(x - R, y)
        ctx.lineTo(x + R, y + R)
      })
    } else {
      // ">" 尖括号
      stroke(() => {
        ctx.moveTo(x - R, y - R)
        ctx.lineTo(x + R, y)
        ctx.lineTo(x - R, y + R)
      })
    }
  } else if (side === 'right') {
    // "]" 方括号
    stroke(() => {
      ctx.moveTo(x - R, y - R)
      ctx.lineTo(x + R * 0.6, y - R)
      ctx.lineTo(x + R * 0.6, y + R)
      ctx.lineTo(x - R, y + R)
    })
  } else {
    // "[" 方括号
    stroke(() => {
      ctx.moveTo(x + R, y - R)
      ctx.lineTo(x - R * 0.6, y - R)
      ctx.lineTo(x - R * 0.6, y + R)
      ctx.lineTo(x + R, y + R)
    })
  }
}

/** 无应答箭头（实心向下） */
function drawNoResponseArrow(
  ctx: UniApp.CanvasContext,
  x: number,
  y: number,
  color: string,
) {
  const w = 3
  const h = 6
  ctx.setFillStyle(color)
  ctx.beginPath()
  ctx.moveTo(x - w, y - h)
  ctx.lineTo(x + w, y - h)
  ctx.lineTo(x + w, y)
  ctx.lineTo(x + w + 2.5, y - 2.5)
  ctx.lineTo(x, y + h)
  ctx.lineTo(x - w - 2.5, y - 2.5)
  ctx.lineTo(x - w, y)
  ctx.closePath()
  ctx.fill()
}
</script>

<style scoped lang="scss">
.audiogram-chart {
  width: 100%;
}

.audiogram-empty {
  padding: 48rpx 0;
  text-align: center;
}

.audiogram-empty__text {
  font-size: 28rpx;
  color: #9ca3af;
}

.audiogram-title {
  display: block;
  margin-bottom: 12rpx;
  font-size: 30rpx;
  font-weight: 600;
  color: #1f2687;
  text-align: center;
}

.audiogram-panel {
  margin-bottom: 24rpx;
}

.audiogram-panel__title {
  display: block;
  font-size: 26rpx;
  font-weight: 600;
  text-align: center;
  margin-bottom: 4rpx;
}

.audiogram-panel__title--right {
  color: #D32F2F;
}

.audiogram-panel__title--left {
  color: #1D5DB8;
}

.audiogram-canvas {
  width: 100%;
  border: 1rpx solid #e5e7eb;
  border-radius: 12rpx;
  background: #fff;
}

/* —— 掩蔽行：标签 + 频率列对齐的数值带（横线覆盖首末掩蔽频率） —— */
.mask-row {
  display: flex;
  align-items: flex-start;
  margin-top: 8rpx;
  font-size: 18rpx;
}

/* 掩蔽行颜色跟随耳色（横线与数值） */
.mask-row--right {
  color: #D32F2F;
}

.mask-row--left {
  color: #1D5DB8;
}

.mask-label {
  flex-shrink: 0;
  width: 120rpx;
  color: #6b7280;
  white-space: nowrap;
}

.mask-values {
  position: relative;
  flex: 1;
  display: flex;
  min-height: 40rpx;
}

.mask-value {
  flex: 1;
  display: flex;
  justify-content: center;
  min-width: 0;
}

.mask-value__text {
  font-size: 18rpx;
  line-height: 24rpx;
}

.mask-line {
  position: absolute;
  top: 28rpx;
  left: 0;
  height: 3rpx;
  background: currentColor;
}

.audiogram-hint {
  display: block;
  margin-top: 8rpx;
  font-size: 22rpx;
  color: #6b7280;
  text-align: center;
}
</style>
