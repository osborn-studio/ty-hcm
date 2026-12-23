<!--
  DP-gram（畸变产物耳声发射）图表组件（计划 203834 任务 0006）
  横轴 f2 频率（对数刻度），纵轴 dB SPL；响应幅值折线 + 噪声底折线对照，
  响应点按 pointResult 着色（通过/未通过）。
-->
<script setup lang="ts">
import type { DpGramSeries } from './chart-data';

import { onMounted, onUnmounted, ref, watch } from 'vue';

import { LineChart } from 'echarts/charts';
import {
  GridComponent,
  LegendComponent,
  TooltipComponent,
} from 'echarts/components';
import * as echarts from 'echarts/core';
import { CanvasRenderer } from 'echarts/renderers';

const props = defineProps<{ series: DpGramSeries }>();

echarts.use([
  LineChart,
  GridComponent,
  TooltipComponent,
  LegendComponent,
  CanvasRenderer,
]);

const chartRef = ref<HTMLDivElement>();
let chartInstance: echarts.ECharts | null = null;

// 通过判定的点色（未通过/未知用灰色，不臆断结论）
const PASS_COLOR = '#52C41A';
const FAIL_COLOR = '#8C8C8C';

// 按 pointResult 判定该点是否通过（设备原文大小写不定，统一小写比对）
function isPassed(result: string): boolean {
  const value = result.toLowerCase();
  return value === 'pass' || value === 'passed' || value === 'ok';
}

// 组装 ECharts 配置
function buildOption(): echarts.EChartsCoreOption {
  return {
    tooltip: { trigger: 'axis' },
    legend: { data: ['DP 响应', '噪声底'], top: 0 },
    grid: { left: 56, right: 24, top: 36, bottom: 44 },
    xAxis: {
      type: 'log',
      name: 'f2 频率 (Hz)',
      nameLocation: 'middle',
      nameGap: 26,
      logBase: 2,
      splitLine: { lineStyle: { type: 'dashed' } },
    },
    yAxis: {
      type: 'value',
      name: 'dB SPL',
      nameLocation: 'middle',
      nameGap: 38,
      splitLine: { lineStyle: { type: 'dashed' } },
    },
    series: [
      {
        name: 'DP 响应',
        type: 'line',
        symbolSize: 10,
        data: props.series.response.map((p) => ({
          value: [p.f2Hz, p.value],
          // 逐点着色：通过绿色、未通过/未知灰色
          itemStyle: { color: isPassed(p.result) ? PASS_COLOR : FAIL_COLOR },
        })),
        lineStyle: { color: '#722ED1', width: 2 },
      },
      {
        name: '噪声底',
        type: 'line',
        symbol: 'none',
        areaStyle: { color: 'rgba(140, 140, 140, 0.18)' },
        lineStyle: { color: '#BFBFBF', type: 'dashed' },
        data: props.series.noise.map((p) => [p.f2Hz, p.value]),
      },
    ],
  };
}

// 初始化并绘制
function renderChart() {
  if (!chartRef.value) return;
  chartInstance ??= echarts.init(chartRef.value);
  chartInstance.setOption(buildOption(), true);
}

// 容器尺寸变化时重绘
function handleResize() {
  chartInstance?.resize();
}

onMounted(() => {
  renderChart();
  globalThis.addEventListener('resize', handleResize);
});

watch(() => props.series, renderChart, { deep: true });

onUnmounted(() => {
  globalThis.removeEventListener('resize', handleResize);
  chartInstance?.dispose();
  chartInstance = null;
});
</script>

<template>
  <div ref="chartRef" class="chart-container"></div>
</template>

<style scoped>
.chart-container {
  width: 100%;
  height: 320px;
}
</style>
