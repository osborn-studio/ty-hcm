<!--
  鼓室图（声导抗）图表组件（计划 203834 任务 0006）
  数据只有峰值参数（无压力-导纳采样序列），故以「压力-导纳」平面散点 + 正常范围参考框呈现，
  用于判读分型 A/As/Ad/B/C。
-->
<script setup lang="ts">
import type { TympanogramPoint } from './chart-data';

import { onMounted, onUnmounted, ref, watch } from 'vue';

import { ScatterChart } from 'echarts/charts';
import {
  GridComponent,
  LegendComponent,
  MarkAreaComponent,
  TooltipComponent,
} from 'echarts/components';
import * as echarts from 'echarts/core';
import { CanvasRenderer } from 'echarts/renderers';

const props = defineProps<{ points: TympanogramPoint[] }>();

echarts.use([
  ScatterChart,
  GridComponent,
  TooltipComponent,
  LegendComponent,
  MarkAreaComponent,
  CanvasRenderer,
]);

const chartRef = ref<HTMLDivElement>();
let chartInstance: echarts.ECharts | null = null;

// 成人鼓室导抗正常参考范围（峰压 -100~+50 daPa，静态声导纳 0.3~1.6 mmho）
const NORMAL_PRESSURE: [number, number] = [-100, 50];
const NORMAL_ADMITTANCE: [number, number] = [0.3, 1.6];

// 组装 ECharts 配置
function buildOption(): echarts.EChartsCoreOption {
  return {
    tooltip: {
      trigger: 'item',
      formatter: (p: any) => {
        const [pressure, admittance, type, ecv] = p.value;
        return `分型：${type}<br/>峰压：${pressure} daPa<br/>静态声导纳：${admittance} mmho<br/>外耳道容积：${ecv ?? '—'} ml`;
      },
    },
    grid: { left: 56, right: 24, top: 32, bottom: 44 },
    xAxis: {
      type: 'value',
      name: '峰压 (daPa)',
      nameLocation: 'middle',
      nameGap: 26,
      min: -400,
      max: 200,
      splitLine: { lineStyle: { type: 'dashed' } },
    },
    yAxis: {
      type: 'value',
      name: '静态声导纳 (mmho)',
      nameLocation: 'middle',
      nameGap: 38,
      min: 0,
      splitLine: { lineStyle: { type: 'dashed' } },
    },
    series: [
      {
        type: 'scatter',
        symbolSize: 16,
        itemStyle: { color: '#13C2C2' },
        label: {
          show: true,
          formatter: (p: any) => p.value[2],
          position: 'top',
          fontWeight: 'bold',
        },
        // 值序：[峰压, 静态声导纳, 分型, 外耳道容积]
        data: props.points.map((p) => [
          p.pressureDaPa,
          p.admittanceMmho,
          p.tympType,
          p.ecvMl ?? null,
        ]),
        // 正常范围参考框：落框内可判为 A 型
        markArea: {
          silent: true,
          itemStyle: { color: 'rgba(82, 196, 26, 0.10)' },
          data: [
            [
              {
                xAxis: NORMAL_PRESSURE[0],
                yAxis: NORMAL_ADMITTANCE[0],
                name: '正常范围',
              },
              { xAxis: NORMAL_PRESSURE[1], yAxis: NORMAL_ADMITTANCE[1] },
            ],
          ],
        },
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

// 数据变化重绘
watch(() => props.points, renderChart, { deep: true });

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
