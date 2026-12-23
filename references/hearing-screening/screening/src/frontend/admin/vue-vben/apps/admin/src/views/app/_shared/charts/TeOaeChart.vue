<!--
  TEOAE（瞬态诱发耳声发射）图表组件（计划 203834 任务 0006）
  按频带呈现发射强度柱状图（通过/未通过着色）+ 信噪比折线（右轴）。
-->
<script setup lang="ts">
import type { TeOaeBand } from './chart-data';

import { onMounted, onUnmounted, ref, watch } from 'vue';

import { BarChart, LineChart } from 'echarts/charts';
import {
  GridComponent,
  LegendComponent,
  TooltipComponent,
} from 'echarts/components';
import * as echarts from 'echarts/core';
import { CanvasRenderer } from 'echarts/renderers';

const props = defineProps<{ bands: TeOaeBand[] }>();

echarts.use([
  BarChart,
  LineChart,
  GridComponent,
  TooltipComponent,
  LegendComponent,
  CanvasRenderer,
]);

const chartRef = ref<HTMLDivElement>();
let chartInstance: echarts.ECharts | null = null;

// 通过/未通过柱色（与 DP-gram 同一套语义色）
const PASS_COLOR = '#52C41A';
const FAIL_COLOR = '#8C8C8C';

// 组装 ECharts 配置
function buildOption(): echarts.EChartsCoreOption {
  return {
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    legend: { data: ['发射强度', '信噪比'], top: 0 },
    grid: { left: 56, right: 56, top: 36, bottom: 44 },
    xAxis: {
      type: 'category',
      name: '频率 (Hz)',
      nameLocation: 'middle',
      nameGap: 26,
      data: props.bands.map((b) => String(b.frequencyHz)),
    },
    yAxis: [
      {
        type: 'value',
        name: 'dB SPL',
        nameLocation: 'middle',
        nameGap: 38,
        splitLine: { lineStyle: { type: 'dashed' } },
      },
      { type: 'value', name: 'SNR (dB)', splitLine: { show: false } },
    ],
    series: [
      {
        name: '发射强度',
        type: 'bar',
        data: props.bands.map((b) => ({
          value: b.emissionStrengthDb,
          // 逐柱着色：该频带是否通过
          itemStyle: { color: b.accepted ? PASS_COLOR : FAIL_COLOR },
        })),
      },
      {
        name: '信噪比',
        type: 'line',
        yAxisIndex: 1,
        symbolSize: 8,
        lineStyle: { color: '#722ED1' },
        itemStyle: { color: '#722ED1' },
        // 缺 SNR 的频带留空（ECharts 对 null 自动断点，不臆造数值）
        data: props.bands.map((b) => b.snRatioDb),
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

watch(() => props.bands, renderChart, { deep: true });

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
