<!--
  医生端 OAE+阻抗检测查看页面（计划 788048 任务 0004）
  只读展示设备 XML 自动回填的 OAE+阻抗数据
-->
<template>
  <div class="doctor-oae p-6">
    <!-- 顶部导航 -->
    <div class="mb-6 flex items-center justify-between">
      <a-button type="text" @click="router.back()">
        <Icon icon="mdi:arrow-left" class="mr-2" />
        返回
      </a-button>
      <h2 class="text-xl font-bold">OAE+阻抗检测</h2>
      <div />
    </div>

    <!-- 受试者信息卡片 -->
    <DoctorSubjectCard
      :loading="subjectLoading"
      :not-found="subjectNotFound"
      :subject="subject"
    />

    <!-- 检测数据展示区 -->
    <a-card title="OAE+阻抗检测结果" class="mb-6">
      <!-- 操作栏 -->
      <div class="mb-4 flex items-center justify-between">
        <span class="text-gray-500">数据来源：检测设备自动回填</span>
        <a-button @click="handleRefresh" :loading="loading">
          <Icon icon="mdi:refresh" class="mr-1" />
          获取检测数据
        </a-button>
      </div>

      <!-- 加载状态 -->
      <a-spin
        v-if="loading && !hasData"
        tip="正在加载检测数据..."
        class="my-8 block"
      />

      <!-- 空态 -->
      <a-empty v-else-if="!hasData" description="暂无检测数据，请等待检测完成">
        <template #image>
          <Icon icon="mdi:database-off" class="text-6xl text-gray-300" />
        </template>
        <a-button type="primary" @click="handleRefresh">刷新重试</a-button>
      </a-empty>

      <!-- Tab 切换左右耳 -->
      <a-tabs v-else v-model:activeKey="activeEar">
        <a-tab-pane key="LEFT" tab="左耳">
          <EarPanel :data="leftEarData" ear="LEFT" />
        </a-tab-pane>
        <a-tab-pane key="RIGHT" tab="右耳">
          <EarPanel :data="rightEarData" ear="RIGHT" />
        </a-tab-pane>
      </a-tabs>
    </a-card>

    <!-- 底部操作 -->
    <div class="flex justify-end gap-4">
      <a-button @click="router.back()">返回</a-button>
      <a-button
        type="primary"
        @click="router.push(`/doctor/result/${subjectId}`)"
      >
        查看全量结果
      </a-button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { message } from 'ant-design-vue';
import { Icon } from '@iconify/vue';
import { useGetDoctorAllResults, useGetDoctorSubject } from '#/api';

import DoctorSubjectCard from '../components/DoctorSubjectCard.vue';
import EarPanel from './components/EarPanel.vue';

const route = useRoute();
const router = useRouter();

// 受试者 ID
const subjectId = computed(() => Number(route.params.subjectId));
const { data: subject, isPending: subjectLoading } = useGetDoctorSubject({
  id: subjectId.value,
});
const { data: allResults, refetch } = useGetDoctorAllResults({
  subjectId: subjectId.value,
});

// 受试者不存在
const subjectNotFound = computed(() => {
  return !subjectLoading.value && subjectId.value > 0 && !subject.value;
});

// 当前激活的耳
const activeEar = ref('LEFT');

// 加载状态
const loading = ref(false);

// 是否有数据
const hasData = computed(() => {
  return leftEarData.value.hasData || rightEarData.value.hasData;
});

// 左耳数据
const leftEarData = computed(() => extractEarData('LEFT'));

// 右耳数据
const rightEarData = computed(() => extractEarData('RIGHT'));

// 从回填结果中提取单耳数据（通过 itemCode 后缀 _L/_R 判断侧别）
function extractEarData(earSide: 'LEFT' | 'RIGHT') {
  // itemCode 后缀：LEFT→_L，RIGHT→_R
  const suffix = earSide === 'LEFT' ? '_L' : '_R';
  const results = allResults.value?.testResults || [];

  // 筛选当前耳的阻抗和 OAE 结果（按 itemCode 后缀匹配侧别）
  const impResults = results.filter(
    (r: any) => r.itemCode?.startsWith('IMP_') && r.itemCode?.endsWith(suffix),
  );
  const oaeResults = results.filter(
    (r: any) => r.itemCode?.startsWith('OAE_') && r.itemCode?.endsWith(suffix),
  );

  // 提取阻抗数据（itemCode 格式：IMP_PROBE_HZ_L、IMP_ECV_L 等）
  const impedance = {
    probeTone: findValueWithSuffix(impResults, 'IMP_PROBE_HZ', suffix),
    ecv: findValueWithSuffix(impResults, 'IMP_ECV', suffix),
    peak: findValueWithSuffix(impResults, 'IMP_PEAK', suffix),
    tw: findValueWithSuffix(impResults, 'IMP_TW', suffix),
    type: findStrValueWithSuffix(impResults, 'IMP_TYMP_TYPE', suffix) || '',
    reflexIpsi: findValueWithSuffix(impResults, 'IMP_REFLEX_IPSI', suffix),
    reflexContra: findValueWithSuffix(impResults, 'IMP_REFLEX_CONTRA', suffix),
    note: findStrValueWithSuffix(impResults, 'IMP_NOTE', suffix) || '',
  };

  // 提取 OAE 数据（itemCode 格式：OAE_RESULT_00_L、OAE_RESULT_01_L 等）
  // 频率编码：00=500Hz, 01=1000Hz, 02=2000Hz, 03=4000Hz
  const oae = {
    freq500: findPassValueWithSuffix(oaeResults, 'OAE_RESULT_00', suffix),
    freq1000: findPassValueWithSuffix(oaeResults, 'OAE_RESULT_01', suffix),
    freq2000: findPassValueWithSuffix(oaeResults, 'OAE_RESULT_02', suffix),
    freq4000: findPassValueWithSuffix(oaeResults, 'OAE_RESULT_03', suffix),
    note: findStrValueWithSuffix(oaeResults, 'OAE_NOTE', suffix) || '',
  };

  const hasData = impResults.length > 0 || oaeResults.length > 0;

  return { impedance, oae, hasData };
}

// 带侧别后缀的数值查找（itemCode = prefix + suffix，如 IMP_ECV_L）
function findValueWithSuffix(
  results: any[],
  prefix: string,
  suffix: string,
): number | null {
  const r = results.find((x) => x.itemCode === `${prefix}${suffix}`);
  return r?.valueNum ?? null;
}

// 带侧别后缀的字符串值查找
function findStrValueWithSuffix(
  results: any[],
  prefix: string,
  suffix: string,
): string | null {
  const r = results.find((x) => x.itemCode === `${prefix}${suffix}`);
  return r?.valueStr ?? null;
}

// 带侧别后缀的通过/未通过值查找（valueStr 大小写不敏感）
function findPassValueWithSuffix(
  results: any[],
  prefix: string,
  suffix: string,
): boolean | null {
  const r = results.find((x) => x.itemCode === `${prefix}${suffix}`);
  if (!r?.valueStr) return null;
  return r.valueStr.toLowerCase() === 'pass';
}

// 刷新数据
async function handleRefresh() {
  loading.value = true;
  try {
    await refetch();
    if (hasData.value) {
      message.success('数据加载完成');
    }
  } catch (err) {
    console.error('刷新失败', err);
    message.error('刷新失败，请重试');
  } finally {
    loading.value = false;
  }
}
</script>

<style scoped>
.doctor-oae {
  min-height: calc(100vh - 64px);
}

/* 修复按钮内 Icon 组件垂直排列问题 */
.ant-btn .iconify {
  display: inline-block !important;
  vertical-align: middle;
}
</style>
