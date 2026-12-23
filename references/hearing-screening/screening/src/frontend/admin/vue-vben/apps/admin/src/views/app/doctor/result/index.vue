<!--
  医生端全量结果查看页面（计划 367700 任务 0012）
  展示受试者基础信息 + 问卷答卷 + 检测数据 + 打印功能
-->
<script setup lang="ts">
import type { AudiogramCurve } from '../../_shared/charts/chart-data';
import type { SubjectInfoRow } from '../../_shared/subject-info/helpers';

import { computed, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { Icon } from '@iconify/vue';
import { useQueryClient } from '@tanstack/vue-query';
import { message, notification } from 'ant-design-vue';

import {
  downloadReportPdf,
  fetchListReportVersions,
  useCompleteDoctorTest,
  useGenerateReport,
  useGetDoctorAllResults,
  useGetDoctorOtoscopyImages,
  useGetSubjectTestItems,
} from '#/api';

import OaeImpedancePanel from './components/OaeImpedancePanel.vue';
import { buildOtoscopyResultRows } from './otoscopy-result';
// 听力图已下沉为共享组件（医生端结果页与检测报告 XML 解析页共用，计划 203834 任务 0006）
import AudiogramChart from '#/views/app/_shared/charts/AudiogramChart.vue';
import { toAudiogramCurves } from '#/views/app/_shared/charts/chart-data';
import OtoscopyReportView from '#/views/app/_shared/otoscopy-report/index.vue';
import { normalizeOtoscopyReports } from '#/views/app/_shared/otoscopy-report/model';

import {
  compactInfoRows,
  genderDisplayText,
  hasDisplayValue,
  toDisplayText,
} from '../../_shared/subject-info/helpers';

const route = useRoute();
const router = useRouter();

// 受试者 ID
const subjectId = computed(() => Number(route.params.subjectId));
const { data: allResults } = useGetDoctorAllResults({
  subjectId: subjectId.value,
});

// 受试者不存在
const subjectNotFound = computed(() => {
  return subjectId.value > 0 && !allResults.value?.subject;
});

// 手机号脱敏
function maskPhone(phone: string): string {
  return phone.replace(/(\d{3})\d{4}(\d{4})/, '$1****$2');
}

// 格式化时间
function formatTime(time?: string): string {
  if (!time) return '—';
  return new Date(time).toLocaleString('zh-CN');
}

// 回访意愿仅在布尔值明确存在时展示。
function followUpDisplayText(value: boolean | null | undefined): string {
  if (value === null || value === undefined) {
    return '';
  }
  return value ? '愿意' : '不愿意';
}

// 受试基础信息仅展示有值的可选字段；编号和筛查时间保持固定展示。
const subjectInfoRows = computed<SubjectInfoRow[]>(() => {
  const subject = allResults.value?.subject;
  if (!subject) {
    return [];
  }
  const optionalRows = compactInfoRows([
    { key: 'name', label: '姓名', value: toDisplayText(subject.name) },
    {
      key: 'age',
      label: '年龄',
      value: hasDisplayValue(subject.age) ? `${subject.age}岁` : '',
    },
    {
      key: 'gender',
      label: '性别',
      value: genderDisplayText(subject.gender),
    },
    {
      key: 'phone',
      label: '联系方式',
      value: hasDisplayValue(subject.phone)
        ? maskPhone(toDisplayText(subject.phone))
        : '',
    },
    {
      key: 'acceptFollowUp',
      label: '回访意愿',
      value: followUpDisplayText(subject.acceptFollowUp),
    },
  ]);
  return [
    {
      key: 'subjectNo',
      label: '编号',
      value: toDisplayText(subject.subjectNo),
    },
    ...optionalRows,
    {
      key: 'screenedAt',
      label: '筛查时间',
      span: 3,
      value: formatTime(subject.screenedAt),
    },
  ];
});

// 问卷答卷表格列
const questionColumns = [
  { title: '序号', dataIndex: 'questionOrder', width: 80 },
  { title: '题目', dataIndex: 'questionTitle' },
  { title: '答案', dataIndex: 'answerValue' },
];

// 听阈数据
interface AudiometryRow {
  ear: 'left' | 'right';
  freq500: string;
  freq1000: string;
  freq2000: string;
  freq4000: string;
  freq8000: string;
  avg: string;
  // 纯音测听备注（TEXT 条目 PT_NOTE_{side} 的 valueStr）
  note: string;
}

const audiometryData = computed<AudiometryRow[]>(() => {
  const results = allResults.value?.testResults || [];
  // 按侧别解析听阈数据
  const leftData = parseAudiometrySide(results, 'L');
  const rightData = parseAudiometrySide(results, 'R');
  return [leftData, rightData];
});

// 听力图直接消费后端共享 Audiogram，不再从 PT_*/BC_* 条目反推并丢失掩蔽/应答。
const audiogramCurves = computed<AudiogramCurve[]>(() => {
  return toAudiogramCurves(allResults.value?.audiogram?.curves ?? []);
});

// 解析单侧听阈数据
function parseAudiometrySide(results: any[], side: string): AudiometryRow {
  const getValue = (freq: string): string => {
    const item = results.find((r) => r.itemCode === `PT_${freq}_${side}`);
    return item?.valueNum !== undefined && item?.valueNum !== null
      ? String(item.valueNum)
      : '—';
  };

  const freq500 = getValue('500');
  const freq1000 = getValue('1000');
  const freq2000 = getValue('2000');
  const freq4000 = getValue('4000');
  const freq8000 = getValue('8000');

  // 计算四频均值（500/1000/2000/4000）
  const fourFreqs = [freq500, freq1000, freq2000, freq4000];
  const validFreqs = fourFreqs.filter((v) => v !== '—').map(Number);
  const avg =
    validFreqs.length === 4
      ? (validFreqs.reduce((a, b) => a + b, 0) / 4).toFixed(1)
      : '—';

  // 纯音测听备注（TEXT 条目 PT_NOTE_{side}，值在 valueStr）
  const noteItem = results.find((r) => r.itemCode === `PT_NOTE_${side}`);
  const note = noteItem?.valueStr || '';

  return {
    avg,
    ear: side === 'L' ? 'left' : 'right',
    freq1000,
    freq2000,
    freq4000,
    freq500,
    freq8000,
    note,
  };
}

// 听阈表格列
const audiometryColumns = [
  { title: '侧别', dataIndex: 'ear', width: 100 },
  { title: '500Hz', dataIndex: 'freq500' },
  { title: '1000Hz', dataIndex: 'freq1000' },
  { title: '2000Hz', dataIndex: 'freq2000' },
  { title: '4000Hz', dataIndex: 'freq4000' },
  { title: '8000Hz', dataIndex: 'freq8000' },
  { title: '平均值', dataIndex: 'avg' },
  { title: '备注', dataIndex: 'note' },
];

// 言语 SRS
const leftSrs = computed<null | number>(() => {
  const results = allResults.value?.testResults || [];
  const item = results.find((r) => r.itemCode === 'SRS_L');
  return item?.valueNum !== undefined && item?.valueNum !== null
    ? Number(item.valueNum)
    : null;
});

const rightSrs = computed<null | number>(() => {
  const results = allResults.value?.testResults || [];
  const item = results.find((r) => r.itemCode === 'SRS_R');
  return item?.valueNum !== undefined && item?.valueNum !== null
    ? Number(item.valueNum)
    : null;
});

// OAE+阻抗数据
interface OaeImpedanceData {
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
}

const leftOaeData = computed<OaeImpedanceData>(() => {
  const results = allResults.value?.testResults || [];
  return parseOaeImpedance(results, 'L');
});

const rightOaeData = computed<OaeImpedanceData>(() => {
  const results = allResults.value?.testResults || [];
  return parseOaeImpedance(results, 'R');
});

// 解析单侧 OAE+阻抗数据
function parseOaeImpedance(results: any[], side: string): OaeImpedanceData {
  // 获取数值字段
  const getNum = (code: string): number | undefined => {
    const item = results.find((r) => r.itemCode === `${code}_${side}`);
    return item?.valueNum !== undefined && item?.valueNum !== null
      ? Number(item.valueNum)
      : undefined;
  };

  // 获取字符串字段
  const getStr = (code: string): string | undefined => {
    const item = results.find((r) => r.itemCode === `${code}_${side}`);
    return item?.valueStr || undefined;
  };

  // 阻抗数据
  const probeTone = getNum('IMP_PROBE_HZ');
  const ecv = getNum('IMP_ECV');
  const peak = getNum('IMP_PEAK');
  const tw = getNum('IMP_TW');
  const type = getStr('IMP_TYMP_TYPE');

  // OAE 数据（4 频率，解析为 boolean）
  const parseOaeFreq = (freq: string): boolean | undefined => {
    const item = results.find(
      (r) => r.itemCode === `OAE_RESULT_${freq}_${side}`,
    );
    if (!item?.valueStr) return undefined;
    // 假设 valueStr 为 "pass" 或 "fail"
    return item.valueStr.toLowerCase() === 'pass';
  };

  const freq500 = parseOaeFreq('00');
  const freq1000 = parseOaeFreq('01');
  const freq2000 = parseOaeFreq('02');
  const freq4000 = parseOaeFreq('03');

  return {
    probeTone,
    ecv,
    peak,
    tw,
    type,
    freq500,
    freq1000,
    freq2000,
    freq4000,
  };
}

// 以受试场次当前组合为权威来源获取耳镜条目定义。
const { data: otoscopyItemData } = useGetSubjectTestItems(
  computed(() => ({
    subjectId: subjectId.value,
    typeCode: 'EAR_EXAM',
  })),
);

// 按真实 itemId 关联耳镜条目定义和已录结果。
const otoscopyRows = computed(() =>
  buildOtoscopyResultRows(
    otoscopyItemData.value?.items || [],
    allResults.value?.testResults || [],
  ),
);

// 懒加载耳镜图文报告，并兼容旧后端仅返回 images 的响应。
const { data: otoscopyData } = useGetDoctorOtoscopyImages({
  subjectId: subjectId.value,
});

const otoscopyReports = computed(() =>
  normalizeOtoscopyReports(otoscopyData.value),
);

// 打印区域 ref
const printArea = ref<HTMLElement | null>(null);

// 完成检测
const queryClient = useQueryClient();
const { mutateAsync: completeTestMutation } = useCompleteDoctorTest();

// 是否显示"完成检测"按钮：仅 SURVEYED/TESTING 状态可操作
const canComplete = computed(() => {
  const status = allResults.value?.subject?.journeyStatus;
  return status === 'SURVEYED' || status === 'TESTING';
});

async function handleComplete() {
  try {
    const resp = await completeTestMutation({
      id: subjectId.value,
      lockVersion: allResults.value?.subject?.lockVersion ?? 0,
    });
    if (resp.completed) {
      notification.success({ message: '检测已完成' });
      // 刷新 dashboard 统计和当前页数据
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['doctorDashboardStats'] }),
        queryClient.invalidateQueries({ queryKey: ['getDoctorAllResults'] }),
      ]);
      router.back();
    } else {
      const unresolved = resp.unresolved || [];
      const names = unresolved.map((u) => u.itemName || u.itemCode).join('、');
      notification.warning({
        message: `还有 ${unresolved.length} 项未填写`,
        description: names,
      });
    }
  } catch (error: any) {
    notification.error({
      message: error?.message || '完成检测失败',
    });
  }
}

// 打印
function handlePrint() {
  window.print();
}

// 导出 PDF
async function handleExport() {
  const hide = message.loading('正在生成 PDF...', 0);
  try {
    // 1. 触发/重新生成报告
    const generateMutation = useGenerateReport();
    const genResult = await generateMutation.mutateAsync({
      subjectRecordId: subjectId.value,
    });
    const reportId = genResult.reportId;

    if (!reportId) {
      message.error('PDF 生成失败:未返回报告 ID');
      return;
    }

    // 2. 轮询等待 SUCCEEDED(最多 30 秒,每 2 秒一次)
    let status = 'GENERATING';
    for (let i = 0; i < 15; i++) {
      await new Promise((resolve) => setTimeout(resolve, 2000));
      const versions = await fetchListReportVersions(subjectId.value);
      const current = versions.items?.find((v) => v.id === reportId);
      if (!current) break;
      status = current.status || 'UNKNOWN';
      if (status === 'SUCCEEDED' || status === 'FAILED') break;
    }

    if (status !== 'SUCCEEDED') {
      message.error('PDF 生成超时,请稍后重试');
      return;
    }

    // 3. 下载 PDF
    const subjectNo = allResults.value?.subject?.subjectNo || 'unknown';
    const dateStr = new Date().toISOString().slice(0, 10).replaceAll('-', '');
    const fileName = `${subjectNo}_${dateStr}_听力检测报告.pdf`;
    await downloadReportPdf(reportId, fileName);
    message.success('PDF 已下载');
  } catch (error) {
    console.error('PDF 导出失败:', error);
    message.error('导出失败,请重试');
  } finally {
    hide();
  }
}
</script>

<template>
  <div class="doctor-result p-6">
    <!-- 顶部操作栏 -->
    <div class="mb-6 flex items-center justify-between">
      <a-button type="text" @click="router.back()">
        <Icon icon="mdi:arrow-left" class="mr-2" />
        返回
      </a-button>
      <h2 class="text-xl font-bold">全量检测结果</h2>
      <div class="flex gap-2">
        <a-button @click="handleExport">
          <Icon icon="mdi:download" class="mr-1" />
          导出
        </a-button>
        <a-button type="primary" @click="handlePrint">
          <Icon icon="mdi:printer" class="mr-1" />
          打印报告
        </a-button>
        <a-popconfirm
          v-if="canComplete"
          title="确认所有检测项目已完成，提交完成检测？"
          ok-text="确认"
          cancel-text="取消"
          @confirm="handleComplete"
        >
          <a-button type="primary" ghost>
            <Icon icon="mdi:check-circle" class="mr-1" />
            完成检测
          </a-button>
        </a-popconfirm>
      </div>
    </div>

    <!-- 打印区域 -->
    <div ref="printArea" class="print-area">
      <!-- 受试者不存在错误提示 -->
      <a-card v-if="subjectNotFound" class="mb-6">
        <a-result
          status="error"
          title="受试者不存在"
          sub-title="请检查受试者编号是否正确"
        />
      </a-card>

      <!-- 受试者加载中 -->
      <a-card v-else-if="!allResults?.subject" class="mb-6">
        <a-spin tip="加载中..." class="block py-8" />
      </a-card>

      <!-- 1. 受试者基础信息 -->
      <a-card v-else title="受试者基础信息" class="mb-6">
        <a-descriptions :column="3" bordered>
          <a-descriptions-item
            v-for="row in subjectInfoRows"
            :key="row.key"
            :label="row.label"
            :span="row.span"
          >
            {{ row.value }}
          </a-descriptions-item>
        </a-descriptions>
      </a-card>

      <!-- 2. 问卷答卷 -->
      <a-card title="问卷答卷" class="mb-6">
        <a-table
          :columns="questionColumns"
          :data-source="allResults?.questionnaireAnswers || []"
          :pagination="false"
          row-key="questionOrder"
          size="small"
        />
      </a-card>

      <!-- 3. 听阈结果 -->
      <a-card title="听阈检测结果" class="mb-6">
        <a-table
          :columns="audiometryColumns"
          :data-source="audiometryData"
          :pagination="false"
          row-key="ear"
          bordered
          size="small"
        >
          <template #bodyCell="{ column, record }">
            <template v-if="column.dataIndex === 'ear'">
              <span
                :class="
                  record.ear === 'left' ? 'text-blue-600' : 'text-red-600'
                "
              >
                {{ record.ear === 'left' ? '左耳' : '右耳' }}
              </span>
            </template>
            <template v-else-if="column.dataIndex === 'avg'">
              <span class="font-semibold">{{ record.avg }}</span>
            </template>
            <template v-else-if="column.dataIndex === 'note'">
              <span class="whitespace-pre-wrap">{{ record.note || '—' }}</span>
            </template>
          </template>
        </a-table>

        <!-- 听力图曲线 -->
        <div v-if="audiogramCurves.length > 0" class="mt-6">
          <AudiogramChart :curves="audiogramCurves" />
        </div>
      </a-card>

      <!-- 4. 言语 SRS -->
      <a-card title="言语识别率" class="mb-6">
        <div class="grid grid-cols-2 gap-6">
          <div class="rounded-lg bg-blue-50 p-4 text-center">
            <div class="mb-2 text-sm text-gray-500">左耳 SRS</div>
            <div class="text-3xl font-bold text-blue-600">
              {{ leftSrs !== null ? `${leftSrs}%` : '—' }}
            </div>
          </div>
          <div class="rounded-lg bg-red-50 p-4 text-center">
            <div class="mb-2 text-sm text-gray-500">右耳 SRS</div>
            <div class="text-3xl font-bold text-red-600">
              {{ rightSrs !== null ? `${rightSrs}%` : '—' }}
            </div>
          </div>
        </div>
      </a-card>

      <!-- 5. OAE+阻抗 -->
      <a-card title="OAE+阻抗检测" class="mb-6">
        <a-tabs>
          <a-tab-pane key="left" tab="左耳">
            <OaeImpedancePanel :data="leftOaeData" ear="left" />
          </a-tab-pane>
          <a-tab-pane key="right" tab="右耳">
            <OaeImpedancePanel :data="rightOaeData" ear="right" />
          </a-tab-pane>
        </a-tabs>
      </a-card>

      <!-- 6. 耳镜检查结果 -->
      <a-card title="耳镜检查结果" class="mb-6">
        <a-descriptions v-if="otoscopyRows.length > 0" :column="2" bordered>
          <a-descriptions-item
            v-for="row in otoscopyRows"
            :key="row.key"
            :label="row.label"
          >
            {{ row.value }}
          </a-descriptions-item>
        </a-descriptions>
        <OtoscopyReportView
          v-if="otoscopyReports.length > 0"
          :class="{ 'mt-4': otoscopyRows.length > 0 }"
          :reports="otoscopyReports"
        />
        <a-empty
          v-if="otoscopyRows.length === 0 && otoscopyReports.length === 0"
          description="暂无耳镜检查数据"
        />
      </a-card>

      <!-- 底部信息 -->
      <div class="mt-8 text-center text-sm text-gray-400">
        <p>打印时间：{{ formatTime(new Date().toISOString()) }}</p>
        <p>本报告由社区听力筛查系统自动生成</p>
      </div>
    </div>
  </div>
</template>

<style scoped>
.doctor-result {
  min-height: calc(100vh - 64px);
}

/* 修复按钮内 Icon 组件垂直排列问题 */
.ant-btn .iconify {
  display: inline-block !important;
  vertical-align: middle;
}

/* 打印样式 */
@media print {
  body * {
    visibility: hidden;
  }

  .print-area,
  .print-area * {
    visibility: visible;
  }

  .print-area {
    position: absolute;
    left: 0;
    top: 0;
    width: 100%;
  }

  /* 隐藏顶部操作栏 */
  .flex.items-center.justify-between {
    display: none !important;
  }
}
</style>
