<!--
  OAE+阻抗检测结果展示面板（结果页子组件）
-->
<template>
  <div class="oae-impedance-panel">
    <!-- 阻抗数据 -->
    <div class="mb-6">
      <h4 class="text-base font-semibold mb-3" :class="earClass">
        {{ ear === 'left' ? '左耳' : '右耳' }} - 声导抗
      </h4>
      <a-descriptions :column="2" size="small" bordered>
        <a-descriptions-item label="探测音 (Hz)">
          {{ data.probeTone ?? '—' }}
        </a-descriptions-item>
        <a-descriptions-item label="外耳道容积 (cc)">
          {{ data.ecv ?? '—' }}
        </a-descriptions-item>
        <a-descriptions-item label="峰值压力 (daPa)">
          {{ data.peak ?? '—' }}
        </a-descriptions-item>
        <a-descriptions-item label="鼓室宽度 (daPa)">
          {{ data.tw ?? '—' }}
        </a-descriptions-item>
        <a-descriptions-item label="鼓室图类型">
          {{ data.type || '—' }}
        </a-descriptions-item>
        <a-descriptions-item label="同侧声反射 (dB)">
          {{ data.reflexIpsi ?? '—' }}
        </a-descriptions-item>
        <a-descriptions-item label="对侧声反射 (dB)" :span="2">
          {{ data.reflexContra ?? '—' }}
        </a-descriptions-item>
        <a-descriptions-item label="备注" :span="2">
          {{ data.note || '—' }}
        </a-descriptions-item>
      </a-descriptions>
    </div>

    <!-- OAE 数据 -->
    <div>
      <h4 class="text-base font-semibold mb-3" :class="earClass">
        {{ ear === 'left' ? '左耳' : '右耳' }} - 耳声发射 (OAE)
      </h4>
      <div class="grid grid-cols-4 gap-4">
        <div
          v-for="freq in frequencies"
          :key="freq"
          class="text-center p-3 rounded-lg"
          :class="getResultClass(freq)"
        >
          <div class="text-sm text-gray-500 mb-1">{{ freq }} Hz</div>
          <div class="text-lg font-semibold">
            {{ getResultText(freq) }}
          </div>
        </div>
      </div>
      <div class="mt-3 text-sm text-gray-500">
        备注：{{ data.oaeNote || '—' }}
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';

const props = defineProps<{
  data: {
    probeTone?: number;
    ecv?: number;
    peak?: number;
    tw?: number;
    type?: string;
    reflexIpsi?: number;
    reflexContra?: number;
    note?: string;
    freq500?: boolean;
    freq1000?: boolean;
    freq2000?: boolean;
    freq4000?: boolean;
    oaeNote?: string;
  };
  ear: 'left' | 'right';
}>();

const earClass = computed(() =>
  props.ear === 'left' ? 'text-blue-600' : 'text-red-600',
);

const frequencies = [500, 1000, 2000, 4000];

function getResult(freq: number): boolean | undefined {
  const key = `freq${freq}` as keyof typeof props.data;
  return props.data[key] as boolean | undefined;
}

function getResultClass(freq: number): string {
  const result = getResult(freq);
  if (result === true) return 'bg-green-50 text-green-600';
  if (result === false) return 'bg-red-50 text-red-600';
  return 'bg-gray-50 text-gray-400';
}

function getResultText(freq: number): string {
  const result = getResult(freq);
  if (result === true) return '通过';
  if (result === false) return '未通过';
  return '—';
}
</script>

<style scoped>
.oae-impedance-panel {
  padding: 8px 0;
}
</style>
