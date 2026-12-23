<script lang="ts" setup>
import type { homeservicev1_MetricSet } from '#/api/generated/admin/service/v1';

import { computed, ref } from 'vue';

import { $t } from '@vben/locales';

import { useHomeDashboard, useHomeLocationDistribution } from '#/api/composables/home';

import LocationDistributionMap from './location-distribution.vue';

// 首页数据看板：当日/当月/累计(Tab 切换) 三指标 + 检测地点分布图(HOM-04)
type DimKey = 'month' | 'today' | 'total';

const selectedDim = ref<DimKey>('today');

const {
  data,
  isFetching,
  isLoading,
  isError,
  refetch: refetchDashboard,
} = useHomeDashboard();
const { data: locData, refetch: refetchLoc } = useHomeLocationDistribution();

// 店员未绑定门店 → 提示态
const isUnbound = computed(
  () =>
    data.value?.scope?.role === 'clerk' &&
    data.value?.scope?.storeBound === false,
);

interface MetricCard {
  footnote: string;
  key: string;
  title: string;
  value: number;
}

// 单指标卡描述
function toCards(m: homeservicev1_MetricSet | undefined): MetricCard[] {
  const purchaseDisabled = data.value?.purchaseDisabled ?? false;
  return [
    {
      key: 'subjects',
      title: $t('page.dashboard.hom.subjects'),
      value: m?.subjects ?? 0,
      footnote: '',
    },
    {
      key: 'verifications',
      title: $t('page.dashboard.hom.verifications'),
      value: m?.verifications ?? 0,
      footnote: '',
    },
    {
      key: 'purchases',
      title: $t('page.dashboard.hom.purchases'),
      // 购机本期未度量（VER-03 未上线）→ 恒 0 + 脚注
      value: purchaseDisabled ? 0 : (m?.purchases ?? 0),
      footnote: purchaseDisabled
        ? $t('page.dashboard.hom.purchaseDisabledTip')
        : '',
    },
  ];
}

// 三时间维度 Tab（当日/当月/累计）
const tabs = computed(() => [
  {
    key: 'today' as DimKey,
    label: $t('page.dashboard.hom.today'),
    metric: data.value?.today,
  },
  {
    key: 'month' as DimKey,
    label: $t('page.dashboard.hom.thisMonth'),
    metric: data.value?.thisMonth,
  },
  {
    key: 'total' as DimKey,
    label: $t('page.dashboard.hom.total'),
    metric: data.value?.total,
  },
]);

// 当前选中维度的指标卡
const cards = computed(() => {
  const current = tabs.value.find((t) => t.key === selectedDim.value);
  return toCards(current?.metric);
});

// 地点散点数据
const locationPoints = computed(() => locData.value?.points ?? []);

// 数字千分位
function formatNumber(n: number): string {
  return n.toLocaleString();
}

// 手动刷新（看板 + 地点分布）
async function handleRefresh() {
  await Promise.all([refetchDashboard(), refetchLoc()]);
}
</script>

<template>
  <div class="p-5">
    <!-- 标题 + 刷新 -->
    <div class="mb-4 flex items-center justify-between">
      <h2 class="text-lg font-semibold">
        {{ $t('page.dashboard.hom.title') }}
      </h2>
      <button
        :disabled="isFetching"
        class="rounded border px-3 py-1 text-sm disabled:opacity-50"
        @click="handleRefresh"
      >
        {{ isFetching ? $t('page.dashboard.hom.refreshing') : $t('page.dashboard.hom.refresh') }}
      </button>
    </div>

    <!-- 加载态 -->
    <div
      v-if="isLoading"
      class="py-20 text-center text-muted-foreground"
    >
      {{ $t('page.dashboard.hom.loading') }}
    </div>

    <!-- 错误态 -->
    <div
      v-else-if="isError"
      class="flex flex-col items-center gap-2 py-20 text-center"
    >
      <span class="text-muted-foreground">
        {{ $t('page.dashboard.hom.loadFailed') }}
      </span>
      <button
        class="rounded border px-3 py-1 text-sm"
        @click="handleRefresh"
      >
        {{ $t('page.dashboard.hom.retry') }}
      </button>
    </div>

    <!-- 未绑定提示态 -->
    <div
      v-else-if="isUnbound"
      class="py-20 text-center text-muted-foreground"
    >
      {{ $t('page.dashboard.hom.unboundTip') }}
    </div>

    <!-- 看板 -->
    <div
      v-else-if="data"
      class="space-y-6"
    >
      <!-- 时间维度切换 -->
      <div class="flex gap-2">
        <button
          v-for="t in tabs"
          :key="t.key"
          :class="[
            'rounded border px-4 py-1.5 text-sm transition-colors',
            selectedDim === t.key
              ? 'border-primary bg-primary text-primary-foreground'
              : 'hover:bg-accent',
          ]"
          @click="selectedDim = t.key"
        >
          {{ t.label }}
        </button>
      </div>

      <!-- 当前维度三指标卡 -->
      <div class="grid grid-cols-1 gap-4 md:grid-cols-3">
        <div
          v-for="card in cards"
          :key="card.key"
          class="rounded-lg border bg-card p-4"
        >
          <div class="text-sm text-muted-foreground">
            {{ card.title }}
          </div>
          <div class="mt-1 text-2xl font-semibold">
            {{ formatNumber(card.value) }}
          </div>
          <div
            v-if="card.footnote"
            class="mt-1 text-xs text-muted-foreground"
          >
            {{ card.footnote }}
          </div>
        </div>
      </div>

      <!-- HOM-04 检测地点分布图 -->
      <section>
        <h3 class="mb-2 font-medium">
          {{ $t('page.dashboard.hom.locationDistribution') }}
        </h3>
        <div
          v-if="!locationPoints.length"
          class="flex h-[360px] items-center justify-center rounded-lg border text-sm text-muted-foreground"
        >
          {{ $t('page.dashboard.hom.noLocationData') }}
        </div>
        <LocationDistributionMap
          v-else
          :points="locationPoints"
          class="overflow-hidden rounded-lg border"
        />
      </section>

      <!-- HOM-05 听力健康分布图：本期不做（占位） -->
      <div
        class="rounded-lg border border-dashed p-4 text-center text-xs text-muted-foreground"
      >
        {{ $t('page.dashboard.hom.healthDistributionPlaceholder') }}
      </div>
    </div>
  </div>
</template>
