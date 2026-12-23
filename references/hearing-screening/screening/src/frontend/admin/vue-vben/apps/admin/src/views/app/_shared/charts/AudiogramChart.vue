<script setup lang="ts">
import type {
  AudiogramConduction,
  AudiogramCurve,
  AudiogramMaskRow,
  AudiogramSide,
  AudiogramSymbol,
} from './chart-data';

import { computed, onMounted, onUnmounted, ref, watch } from 'vue';

import { $t } from '@vben/locales';

import { LineChart, ScatterChart } from 'echarts/charts';
import {
  GridComponent,
  TitleComponent,
  TooltipComponent,
} from 'echarts/components';
import * as echarts from 'echarts/core';
import { CanvasRenderer } from 'echarts/renderers';

import {
  audiogramFrequencies,
  audiogramMaskRows,
  audiogramSegments,
  audiogramSymbol,
  splitAudiogramPanels,
} from './chart-data';

const props = defineProps<{
  curves: AudiogramCurve[];
}>();

echarts.use([
  LineChart,
  ScatterChart,
  GridComponent,
  TooltipComponent,
  TitleComponent,
  CanvasRenderer,
]);

const rightChartRef = ref<HTMLDivElement>();
const leftChartRef = ref<HTMLDivElement>();
let rightChart: echarts.ECharts | null = null;
let leftChart: echarts.ECharts | null = null;

const frequencies = computed(() => audiogramFrequencies(props.curves));
const panels = computed(() => splitAudiogramPanels(props.curves));
const rightMaskRows = computed(() => audiogramMaskRows(panels.value.right));
const leftMaskRows = computed(() => audiogramMaskRows(panels.value.left));

const EAR_COLORS: Record<'left' | 'right', string> = {
  left: '#1D5DB8',
  right: '#D32F2F',
};

const SYMBOLS: Record<AudiogramSymbol, string> = {
  'right-air': 'emptyCircle',
  'left-air':
    'path://M-6,-4 L-4,-6 L0,-2 L4,-6 L6,-4 L2,0 L6,4 L4,6 L0,2 L-4,6 L-6,4 L-2,0 Z',
  'right-air-masked': 'emptyTriangle',
  'left-air-masked': 'emptyRect',
  'right-bone': 'path://M4,-6 L6,-4 L-2,0 L6,4 L4,6 L-6,0 Z',
  'left-bone': 'path://M-4,-6 L-6,-4 L2,0 L-6,4 L-4,6 L6,0 Z',
  'right-bone-masked':
    'path://M-5,-6 L5,-6 L5,-4 L-3,-4 L-3,4 L5,4 L5,6 L-5,6 Z',
  'left-bone-masked':
    'path://M-5,-6 L5,-6 L5,6 L-5,6 L-5,4 L3,4 L3,-4 L-5,-4 Z',
};

const NO_RESPONSE_ARROW =
  'path://M-1,-6 L1,-6 L1,1 L4,-2 L6,0 L0,6 L-6,0 L-4,-2 L-1,1 Z';

watch(
  () => props.curves,
  () => renderCharts(),
  { deep: true },
);

onMounted(() => {
  if (rightChartRef.value) rightChart = echarts.init(rightChartRef.value);
  if (leftChartRef.value) leftChart = echarts.init(leftChartRef.value);
  renderCharts();
  window.addEventListener('resize', resizeCharts);
});

onUnmounted(() => {
  window.removeEventListener('resize', resizeCharts);
  rightChart?.dispose();
  leftChart?.dispose();
  rightChart = null;
  leftChart = null;
});

function resizeCharts() {
  rightChart?.resize();
  leftChart?.resize();
}

function renderCharts() {
  rightChart?.setOption(panelOption('right', panels.value.right), true);
  leftChart?.setOption(panelOption('left', panels.value.left), true);
}

function panelOption(side: 'left' | 'right', curves: AudiogramCurve[]) {
  const color = EAR_COLORS[side];
  return {
    animation: false,
    color: [color],
    title: {
      text:
        side === 'right'
          ? $t('page.deviceFile.audiogram.rightEar')
          : $t('page.deviceFile.audiogram.leftEar'),
      left: 'center',
      top: 2,
      textStyle: { color, fontSize: 14, fontWeight: 600 },
    },
    tooltip: {
      trigger: 'item',
      formatter: formatTooltip,
    },
    grid: {
      left: 48,
      right: 18,
      top: 38,
      bottom: 42,
      containLabel: false,
    },
    // boundaryGap:false 使频率刻度落在竖直网格线上，点位才能对齐横竖线交叉点；
    // true 时点位落在带状中心、网格线落在带间，导致所有点都偏离竖线。
    xAxis: {
      type: 'category',
      boundaryGap: false,
      data: frequencies.value.map(String),
      name: $t('page.deviceFile.audiogram.freqHz'),
      nameLocation: 'center',
      nameGap: 28,
      axisLabel: { fontSize: 9, interval: 0 },
      axisLine: { lineStyle: { color } },
      splitLine: { lineStyle: { color: '#E5E7EB' }, show: true },
    },
    yAxis: {
      type: 'value',
      min: -10,
      max: 120,
      interval: 10,
      inverse: true,
      name: 'dB HL',
      nameGap: 8,
      nameTextStyle: { fontSize: 10 },
      axisLabel: { fontSize: 9 },
      axisLine: { lineStyle: { color }, show: true },
      splitLine: { lineStyle: { color: '#E5E7EB' }, show: true },
    },
    series: buildPanelSeries(side, curves),
  };
}

function buildPanelSeries(side: 'left' | 'right', curves: AudiogramCurve[]) {
  const color = EAR_COLORS[side];
  const series: Array<Record<string, unknown>> = [];
  for (const curve of curves) {
    if (curve.conduction !== 'air' && curve.conduction !== 'bone') continue;
    const conduction = curve.conduction;
    const name = conductionName(conduction);

    for (const segment of audiogramSegments(curve.points)) {
      series.push({
        type: 'line',
        name,
        data: [
          [String(segment.from.freqHz), segment.from.thresholdDb],
          [String(segment.to.freqHz), segment.to.thresholdDb],
        ],
        showSymbol: false,
        silent: true,
        lineStyle: {
          color,
          width: 2,
          type: conduction === 'bone' ? 'dashed' : 'solid',
        },
        tooltip: { show: false },
      });
    }

    for (const masked of [false, true]) {
      const points = curve.points.filter(
        (point) => (point.maskingDb !== undefined) === masked,
      );
      if (points.length === 0) continue;
      const symbol = SYMBOLS[audiogramSymbol(side, conduction, masked)];
      // 自定义 path 符号默认实心填充，与同坐标的其他符号（气导/骨导/掩蔽）
      // 叠加时会相互遮挡导致显示不清；改为透明填充 + 彩色描边，使各符号彼此可见。
      // ECharts 内置 empty* 形状本身即为中空，保持原填充色即可。
      const isPath = symbol.startsWith('path://');
      series.push({
        type: 'scatter',
        name,
        data: points.map((point) => [
          String(point.freqHz),
          point.thresholdDb,
          point.responseStatus,
          point.maskingDb,
        ]),
        symbol,
        symbolSize: 13,
        itemStyle: {
          color: isPath ? 'transparent' : color,
          borderColor: color,
          borderWidth: isPath ? 2 : 1.8,
        },
        // 骨导置于气导之上，便于同点位叠加判读（两者均中空，互不遮挡）
        z: conduction === 'bone' ? 4 : 2,
      });
    }

    const noResponse = curve.points.filter(
      (point) => point.responseStatus === 'no_response',
    );
    if (noResponse.length > 0) {
      series.push({
        type: 'scatter',
        name: $t('page.deviceFile.audiogram.noResponse'),
        data: noResponse.map((point) => [
          String(point.freqHz),
          point.thresholdDb,
        ]),
        symbol: NO_RESPONSE_ARROW,
        symbolOffset: [0, 10],
        symbolSize: 11,
        itemStyle: { color },
        silent: true,
        tooltip: { show: false },
        z: 10,
      });
    }
  }
  return series;
}

function formatTooltip(params: {
  data?: unknown;
  seriesName?: string;
}): string {
  const data = Array.isArray(params.data) ? params.data : [];
  const frequency = data[0] ?? '—';
  const threshold = data[1] ?? '—';
  const response =
    data[2] === 'no_response'
      ? $t('page.deviceFile.audiogram.noResponse')
      : $t('page.deviceFile.audiogram.normalResponse');
  const masking =
    data[3] === undefined
      ? ''
      : `<br/>${$t('page.deviceFile.audiogram.maskingDb')}: ${data[3]} dB`;
  return `${params.seriesName ?? ''}<br/>${frequency} Hz · ${threshold} dB HL<br/>${response}${masking}`;
}

function conductionName(conduction: AudiogramConduction): string {
  return conduction === 'bone'
    ? $t('page.deviceFile.audiogram.boneConduction')
    : $t('page.deviceFile.audiogram.airConduction');
}

function maskValue(
  row: AudiogramMaskRow,
  frequency: number,
): number | undefined {
  return row.points.find((point) => point.freqHz === frequency)?.maskingDb;
}

// 掩蔽横线只覆盖当前行首末有效频率，数值按同一频率网格叠放在线上方。
function maskLineStyle(row: AudiogramMaskRow): Record<string, string> {
  const indexes = row.points
    .map((point) => frequencies.value.indexOf(point.freqHz))
    .filter((index) => index >= 0);
  if (indexes.length === 0) return { display: 'none' };
  const start = Math.min(...indexes) + 1;
  const end = Math.max(...indexes) + 2;
  return { gridColumn: `${start} / ${end}`, gridRow: '1' };
}

function maskLabel(row: AudiogramMaskRow): string {
  return row.conduction === 'bone'
    ? $t('page.deviceFile.audiogram.boneMasking')
    : $t('page.deviceFile.audiogram.airMasking');
}

function panelColor(side: AudiogramSide): string {
  return side === 'right' ? EAR_COLORS.right : EAR_COLORS.left;
}
</script>

<template>
  <section class="audiogram-chart">
    <div class="audiogram-title">
      {{ $t('page.deviceFile.audiogram.title') }}
    </div>
    <div class="audiogram-panels">
      <div class="audiogram-panel">
        <div ref="rightChartRef" class="chart-container"></div>
        <div
          v-for="row in rightMaskRows"
          :key="row.conduction"
          class="mask-row"
          :style="{ color: panelColor('right') }"
        >
          <span class="mask-label">{{ maskLabel(row) }}</span>
          <div
            class="mask-values"
            :style="{
              gridTemplateColumns: `repeat(${frequencies.length}, minmax(0, 1fr))`,
            }"
          >
            <span class="mask-line" :style="maskLineStyle(row)"></span>
            <span
              v-for="(frequency, index) in frequencies"
              :key="frequency"
              class="mask-value"
              :style="{ gridColumn: index + 1, gridRow: 1 }"
            >
              <small v-if="maskValue(row, frequency) !== undefined">
                {{ maskValue(row, frequency) }}
              </small>
            </span>
          </div>
        </div>
      </div>

      <div class="audiogram-panel">
        <div ref="leftChartRef" class="chart-container"></div>
        <div
          v-for="row in leftMaskRows"
          :key="row.conduction"
          class="mask-row"
          :style="{ color: panelColor('left') }"
        >
          <span class="mask-label">{{ maskLabel(row) }}</span>
          <div
            class="mask-values"
            :style="{
              gridTemplateColumns: `repeat(${frequencies.length}, minmax(0, 1fr))`,
            }"
          >
            <span class="mask-line" :style="maskLineStyle(row)"></span>
            <span
              v-for="(frequency, index) in frequencies"
              :key="frequency"
              class="mask-value"
              :style="{ gridColumn: index + 1, gridRow: 1 }"
            >
              <small v-if="maskValue(row, frequency) !== undefined">
                {{ maskValue(row, frequency) }}
              </small>
            </span>
          </div>
        </div>
      </div>
    </div>
    <div class="audiogram-hint">
      {{ $t('page.deviceFile.audiogram.noResponseHint') }}
    </div>
  </section>
</template>

<style scoped lang="scss">
.audiogram-chart {
  width: 100%;
}

.audiogram-title {
  margin-bottom: 4px;
  font-size: 15px;
  font-weight: 600;
  color: #1f2687;
  text-align: center;
}

.audiogram-panels {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 12px;
}

.audiogram-panel {
  min-width: 0;
}

.chart-container {
  width: 100%;
  height: 330px;
}

.mask-row {
  display: grid;
  grid-template-columns: 48px minmax(0, 1fr);
  min-height: 28px;
  padding-right: 18px;
  font-size: 10px;
}

.mask-label {
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
}

.mask-values {
  display: grid;
  align-items: start;
  min-height: 24px;
}

.mask-line {
  align-self: end;
  margin-bottom: 3px;
  border-top: 2px solid currentcolor;
}

.mask-value {
  z-index: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  min-width: 0;
  line-height: 12px;
}

.mask-value small {
  font-size: 9px;
}

.audiogram-hint {
  margin-top: 4px;
  font-size: 11px;
  color: hsl(var(--muted-foreground));
  text-align: center;
}

@media (width <= 900px) {
  .audiogram-panels {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
