<!--
  医生端工作台页面（计划 367700 任务 0006 + 614626 任务 0006）
  展示今日统计 + 动态检测项目入口卡片（按活动配置）
-->
<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useRouter } from 'vue-router';

import { Icon } from '@iconify/vue';
import { message } from 'ant-design-vue';

import {
  useGetDoctorActivities,
  useGetDoctorDashboardStats,
  useGetTestTypesByComboId,
} from '#/api';

const router = useRouter();
const { data: statsData } = useGetDoctorDashboardStats();

// 获取活动列表（计划 614626）
const { data: activitiesData } = useGetDoctorActivities();
const activities = computed(() => activitiesData.value?.activities || []);

// 当前选中的活动 ID（异步数据到达后由下方 watch 兜底选中首项）
const selectedActivityId = ref<number | undefined>();

// 活动列表到达后默认选中首项；仅在未选中时设置，避免覆盖用户已做的选择
watch(
  activities,
  (list) => {
    if (!selectedActivityId.value && list.length > 0) {
      selectedActivityId.value = list[0]?.id;
    }
  },
  { immediate: true },
);

// 当前选中的活动
const selectedActivity = computed(() =>
  activities.value.find((a) => a.id === selectedActivityId.value),
);

// 根据活动查询检测项目类型：传入 computed 而非解包后的值，
// 切换活动 → comboId 变化 → queryKey 变化 → vue-query 自动重查（无需手工 refetch）
const testTypesRequest = computed(() => ({
  comboId: selectedActivity.value?.testComboId || 0,
}));
const { data: testTypesData, isFetching: isFetchingTestTypes } =
  useGetTestTypesByComboId(testTypesRequest);

const availableTestTypes = computed(() => testTypesData.value?.testTypes || []);

// 当前日期
const currentDate = computed(() => {
  const now = new Date();
  const year = now.getFullYear();
  const month = String(now.getMonth() + 1).padStart(2, '0');
  const day = String(now.getDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
});

// 统计数据
const stats = computed(() => statsData.value?.stats);

// 检测项目类型配置映射（typeCode → UI 配置）
const testTypeConfigMap: Record<
  string,
  {
    action: string;
    bgColor: string;
    color: string;
    desc: string;
    icon: string;
    route: string;
    title: string;
  }
> = {
  PURE_TONE: {
    icon: 'mdi:ear-hearing',
    color: '#10b981',
    bgColor: '#ecfdf5',
    title: '听阈',
    desc: '纯音听阈测试，评估受试者对各频率声音的感知能力。',
    action: '开始检测',
    route: 'audiometry',
  },
  EAR_EXAM: {
    icon: 'mdi:stethoscope',
    color: '#3b82f6',
    bgColor: '#eff6ff',
    title: '耳镜',
    desc: '外耳道及鼓膜检查，排查炎症、阻塞或形态异常等物理病变。',
    action: '开始检测',
    route: 'otoscopy',
  },
  OAE_IMPEDANCE: {
    icon: 'mdi:waveform',
    color: '#8b5cf6',
    bgColor: '#f5f3ff',
    title: 'OAE+阻抗',
    desc: '耳声发射+声导抗检测，评估耳蜗功能和鼓膜活动度。',
    action: '开始检测',
    route: 'oae',
  },
  SPEECH: {
    icon: 'mdi:account-voice',
    color: '#f97316',
    bgColor: '#fff7ed',
    title: '言语',
    desc: '言语识别率检测，评估受试者在安静环境下的言语理解能力。',
    action: '开始检测',
    route: 'speech',
  },
  result: {
    icon: 'mdi:file-document-multiple',
    color: '#ef4444',
    bgColor: '#fef2f2',
    title: '查看病人测试结果',
    desc: '查看受试者的全量检测结果，支持打印筛查报告。',
    action: '查看结果',
    route: 'result',
  },
};

// 获取检测项目配置
function getTestTypeConfig(typeCode: string) {
  return (
    testTypeConfigMap[typeCode] || {
      icon: 'mdi:help-circle',
      color: '#6b7280',
      bgColor: '#f3f4f6',
      title: typeCode,
      desc: '未知检测类型',
      action: '开始检测',
      route: typeCode.toLowerCase(),
    }
  );
}

// 跳转到检测页（携带 activityId）
function navigateToTest(typeCode: string) {
  const config =
    typeCode === 'result'
      ? testTypeConfigMap.result
      : getTestTypeConfig(typeCode);

  if (!config) {
    message.error(`未知的检测类型：${typeCode}`);
    return;
  }

  // "查看结果" 跳转到结果页（需要先选择受试者）
  if (config.route === 'result') {
    router.push('/doctor/scan/result');
  } else {
    // 其他检测类型跳转到扫码识别页（携带 activityId）
    router.push(
      `/doctor/scan/${config.route}?activityId=${selectedActivityId.value}`,
    );
  }
}

// 切换活动：检测项目类型由 testTypesRequest 响应式驱动自动重查，此处仅作用户反馈
function onActivityChange() {
  message.success(`已切换到活动：${selectedActivity.value?.name}`);
}

// 格式化日期
function formatDate(dateStr: string): string {
  if (!dateStr) return '';
  return new Date(dateStr).toLocaleDateString('zh-CN');
}
</script>

<template>
  <div class="doctor-dashboard p-6">
    <!-- 标题区 -->
    <div class="mb-6">
      <h1 class="text-3xl font-bold text-gray-800">检测工作台</h1>
      <p class="mt-2 text-lg text-gray-500">
        当前日期：{{ currentDate }} | 请选择检测项目开始筛查工作
      </p>
    </div>

    <!-- 活动选择器（计划 614626） -->
    <a-card class="mb-6">
      <div class="flex items-center gap-4">
        <span class="font-medium">当前活动：</span>
        <a-select
          v-model:value="selectedActivityId"
          style="width: 400px"
          @change="onActivityChange"
          placeholder="请选择活动"
        >
          <a-select-option
            v-for="act in activities"
            :key="act.id"
            :value="act.id"
          >
            {{ act.name }} ({{ formatDate(act.startDate || '') }} -
            {{ formatDate(act.endDate || '') }})
          </a-select-option>
        </a-select>
      </div>
    </a-card>

    <!-- 统计卡片行 -->
    <div class="mb-8 grid grid-cols-3 gap-4">
      <a-card>
        <a-statistic
          title="今日待检"
          :value="stats?.pendingCount ?? 0"
          :value-style="{ color: '#1890ff' }"
        />
      </a-card>
      <a-card>
        <a-statistic
          title="今日已检"
          :value="stats?.completedCount ?? 0"
          :value-style="{ color: '#52c41a' }"
        />
      </a-card>
      <a-card>
        <a-statistic
          title="异常数"
          :value="stats?.abnormalCount ?? 0"
          :value-style="{ color: '#cf1322' }"
        />
      </a-card>
    </div>

    <!-- 检测项目卡片网格（动态渲染） -->
    <a-empty v-if="activities.length === 0" description="暂无可参与的活动" />
    <!-- 切换活动重查期间显示 loading，避免残留上一个活动的检测项目卡片 -->
    <div v-else-if="isFetchingTestTypes" class="py-20 text-center">
      <a-spin tip="加载检测项目..." />
    </div>
    <a-empty
      v-else-if="availableTestTypes.length === 0"
      description="该活动未配置检测项目"
    />
    <div v-else class="grid grid-cols-3 gap-4">
      <div
        v-for="testType in availableTestTypes"
        :key="testType.typeCode"
        class="test-card group relative cursor-pointer overflow-hidden rounded-xl border border-gray-100 bg-white shadow-sm transition-all duration-300 hover:-translate-y-1 hover:shadow-lg"
        @click="testType.typeCode && navigateToTest(testType.typeCode)"
      >
        <!-- 左侧彩色条纹 -->
        <div
          v-if="testType.typeCode"
          class="absolute bottom-0 left-0 top-0 w-1.5"
          :style="{
            backgroundColor: getTestTypeConfig(testType.typeCode).color,
          }"
        ></div>
        <div class="p-6">
          <!-- 图标 -->
          <div
            v-if="testType.typeCode"
            class="mb-4 flex h-12 w-12 items-center justify-center rounded-xl transition-transform duration-300 group-hover:scale-110"
            :style="{
              backgroundColor: getTestTypeConfig(testType.typeCode).bgColor,
            }"
          >
            <Icon
              :icon="getTestTypeConfig(testType.typeCode).icon"
              class="text-2xl"
              :style="{ color: getTestTypeConfig(testType.typeCode).color }"
            />
          </div>
          <!-- 标题和描述 -->
          <h3
            v-if="testType.typeCode"
            class="mb-1 text-lg font-bold text-gray-800"
          >
            {{ getTestTypeConfig(testType.typeCode).title }}
          </h3>
          <p
            v-if="testType.typeCode"
            class="line-clamp-2 text-sm leading-relaxed text-gray-500"
          >
            {{ getTestTypeConfig(testType.typeCode).desc }}
          </p>
          <!-- 操作提示 -->
          <div
            v-if="testType.typeCode"
            class="mt-4 flex items-center gap-1 text-sm font-semibold"
            :style="{ color: getTestTypeConfig(testType.typeCode).color }"
          >
            <span>{{ getTestTypeConfig(testType.typeCode).action }}</span>
            <Icon icon="mdi:chevron-right" />
          </div>
        </div>
      </div>

      <!-- 固定卡片：查看病人测试结果 -->
      <div
        v-if="testTypeConfigMap.result"
        class="test-card group relative cursor-pointer overflow-hidden rounded-xl border border-gray-100 bg-white shadow-sm transition-all duration-300 hover:-translate-y-1 hover:shadow-lg"
        @click="navigateToTest('result')"
      >
        <div
          class="absolute bottom-0 left-0 top-0 w-1.5"
          :style="{ backgroundColor: testTypeConfigMap.result!.color }"
        ></div>
        <div class="p-6">
          <div
            class="mb-4 flex h-12 w-12 items-center justify-center rounded-xl transition-transform duration-300 group-hover:scale-110"
            :style="{ backgroundColor: testTypeConfigMap.result!.bgColor }"
          >
            <Icon
              :icon="testTypeConfigMap.result!.icon"
              class="text-2xl"
              :style="{ color: testTypeConfigMap.result!.color }"
            />
          </div>
          <h3 class="mb-1 text-lg font-bold text-gray-800">
            {{ testTypeConfigMap.result!.title }}
          </h3>
          <p class="line-clamp-2 text-sm leading-relaxed text-gray-500">
            {{ testTypeConfigMap.result!.desc }}
          </p>
          <div
            class="mt-4 flex items-center gap-1 text-sm font-semibold"
            :style="{ color: testTypeConfigMap.result!.color }"
          >
            <span>{{ testTypeConfigMap.result!.action }}</span>
            <Icon icon="mdi:chevron-right" />
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.doctor-dashboard {
  min-height: calc(100vh - 64px);
}

.test-card {
  border-radius: 16px;
}

.test-card:hover {
  box-shadow:
    0 20px 25px -5px rgb(0 0 0 / 0.1),
    0 8px 10px -6px rgb(0 0 0 / 0.1);
}
</style>
