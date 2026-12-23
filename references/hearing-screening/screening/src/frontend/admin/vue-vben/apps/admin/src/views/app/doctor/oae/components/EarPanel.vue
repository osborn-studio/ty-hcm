<!--
  OAE+阻抗检测 - 单耳数据只读展示面板（计划 788048 任务 0004）
-->
<template>
  <div class="ear-panel">
    <!-- 阻抗数据 -->
    <div class="mb-6">
      <h4 class="text-lg font-semibold mb-4" :class="earClass">
        {{ earLabel }} - 声导抗
      </h4>
      <a-descriptions :column="3" bordered size="small">
        <a-descriptions-item label="探测音 (Hz)">
          {{ data.impedance.probeTone ?? '—' }}
        </a-descriptions-item>
        <a-descriptions-item label="外耳道容积 (cc)">
          {{ data.impedance.ecv ?? '—' }}
        </a-descriptions-item>
        <a-descriptions-item label="峰值压力 (daPa)">
          {{ data.impedance.peak ?? '—' }}
        </a-descriptions-item>
        <a-descriptions-item label="鼓室宽度 (daPa)">
          {{ data.impedance.tw ?? '—' }}
        </a-descriptions-item>
        <a-descriptions-item label="鼓室图类型">
          <a-tag v-if="data.impedance.type" :color="typeColor">
            {{ data.impedance.type }} 型
          </a-tag>
          <span v-else>—</span>
        </a-descriptions-item>
        <a-descriptions-item label="同侧声反射 (dB)">
          {{ data.impedance.reflexIpsi ?? '—' }}
        </a-descriptions-item>
        <a-descriptions-item label="对侧声反射 (dB)" :span="3">
          {{ data.impedance.reflexContra ?? '—' }}
        </a-descriptions-item>
      </a-descriptions>
      <div v-if="data.impedance.note" class="mt-3 text-gray-500 text-sm">
        <span class="font-medium">备注：</span>{{ data.impedance.note }}
      </div>
    </div>

    <!-- OAE 数据 -->
    <div>
      <h4 class="text-lg font-semibold mb-4" :class="earClass">
        {{ earLabel }} - 耳声发射 (OAE)
      </h4>
      <div class="grid grid-cols-4 gap-4">
        <div
          v-for="freq in frequencies"
          :key="freq.key"
          class="oae-freq-card p-4 rounded-lg text-center"
          :class="oaeCardClass(freq.key)"
        >
          <div class="text-gray-500 text-sm mb-2">{{ freq.label }}</div>
          <div class="text-2xl mb-1">
            {{ freqIcon(freq.key) }}
          </div>
          <div class="text-sm font-medium">
            {{ freqText(freq.key) }}
          </div>
        </div>
      </div>
      <div v-if="data.oae.note" class="mt-3 text-gray-500 text-sm">
        <span class="font-medium">备注：</span>{{ data.oae.note }}
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';

const props = defineProps<{
  data: {
    impedance: {
      probeTone: number | null;
      ecv: number | null;
      peak: number | null;
      tw: number | null;
      type: string;
      reflexIpsi: number | null;
      reflexContra: number | null;
      note: string;
    };
    oae: {
      freq500: boolean | null;
      freq1000: boolean | null;
      freq2000: boolean | null;
      freq4000: boolean | null;
      note: string;
    };
    hasData: boolean;
  };
  ear: 'LEFT' | 'RIGHT';
}>();

// 耳别标签
const earLabel = computed(() => (props.ear === 'LEFT' ? '左耳' : '右耳'));

// 耳别颜色
const earClass = computed(() =>
  props.ear === 'LEFT' ? 'text-blue-600' : 'text-red-600',
);

// 鼓室图类型颜色
const typeColor = computed(() => {
  const type = props.data.impedance.type;
  if (type === 'A') return 'green';
  if (type === 'As' || type === 'Ad') return 'blue';
  if (type === 'B') return 'red';
  if (type === 'C') return 'orange';
  return 'default';
});

// OAE 频率列表
const frequencies = [
  { key: 'freq500', label: '500 Hz' },
  { key: 'freq1000', label: '1000 Hz' },
  { key: 'freq2000', label: '2000 Hz' },
  { key: 'freq4000', label: '4000 Hz' },
];

// OAE 频率键列表
type OaeFreqKey = 'freq500' | 'freq1000' | 'freq2000' | 'freq4000';

// 获取 OAE 值
function getOaeValue(key: string): boolean | null {
  const oaeData = props.data.oae;
  if (key in oaeData) {
    const value = oaeData[key as OaeFreqKey];
    // 确保返回 boolean 或 null，排除 string 类型
    return typeof value === 'boolean' ? value : null;
  }
  return null;
}

// OAE 卡片样式
function oaeCardClass(key: string): string {
  const value = getOaeValue(key);
  if (value === null) return 'bg-gray-50';
  if (value === true) return 'bg-green-50 border border-green-200';
  return 'bg-red-50 border border-red-200';
}

// OAE 图标
function freqIcon(key: string): string {
  const value = getOaeValue(key);
  if (value === null) return '—';
  return value ? '✅' : '❌';
}

// OAE 文本
function freqText(key: string): string {
  const value = getOaeValue(key);
  if (value === null) return '未检测';
  return value ? '通过' : '未通过';
}
</script>

<style scoped>
.ear-panel {
  padding: 16px 0;
}

.oae-freq-card {
  transition: all 0.2s;
}
</style>
