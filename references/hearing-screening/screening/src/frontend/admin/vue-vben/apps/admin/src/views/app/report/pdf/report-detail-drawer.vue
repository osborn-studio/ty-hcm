<script lang="ts" setup>
import type {
  screeningservicev1_RptReport,
  screeningservicev1_RptReportSummary,
} from '#/api';

import { computed, ref } from 'vue';
import { useRouter } from 'vue-router';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';
import dayjs from 'dayjs';

import {
  datJourneyStatusToColor,
  datJourneyStatusToName,
  fetchListReportVersions,
  fetchReportSummary,
  reportStatusToColor,
  reportStatusToName,
  reportTriggerToName,
} from '#/api';

import AudiogramChart from '../../_shared/charts/AudiogramChart.vue';
import { toAudiogramCurves } from '../../_shared/charts/chart-data';
import OtoscopyReportView from '../../_shared/otoscopy-report/index.vue';
import {
  compactInfoRows,
  genderDisplayText,
} from '../../_shared/subject-info/helpers';

// 事件:预览/下载由父组件统一承载(0005 接线,复用列表同一通道)
const emit = defineEmits<{
  download: [report: screeningservicev1_RptReport];
  preview: [report: screeningservicev1_RptReport];
}>();

// 报告详情抽屉(PRD RPT-R30/R31,契约 §2.2/§2.4;计划 526096 按 D-09 改造):
// 四区 Tabs=受试信息/问卷信息/XML 数据详情/PDF 版本(筛查结论章节已删,RD-09);
// XML 明细按服务端下发的表格模型通用渲染,前端不做设备格式解析(RPT-R34);
// 汇总为实时视图,PDF 为生成时刻快照(版本区展示快照提示)。

const router = useRouter();

// 当前受试记录与数据(打开时加载)
const subjectRecordId = ref(0);
const summary = ref<screeningservicev1_RptReportSummary>();
const versions = ref<screeningservicev1_RptReport[]>([]);

// 抽屉标题:编号 + 最新版本
const title = computed(() => {
  const no = summary.value?.header?.subjectNo ?? '';
  return `${$t('page.report.action.detail')} ${no}`;
});

const [Drawer, drawerApi] = useVbenDrawer({
  footer: false,
  onOpenChange(isOpen) {
    if (isOpen) {
      const data = drawerApi.getData<{ subjectRecordId: number }>();
      subjectRecordId.value = data?.subjectRecordId ?? 0;
      summary.value = undefined;
      versions.value = [];
      loadDetail();
    }
  },
});

// 打开时并行加载汇总与版本历史(实时视图)
async function loadDetail() {
  drawerApi.setState({ loading: true });
  try {
    const [s, v] = await Promise.all([
      fetchReportSummary(subjectRecordId.value),
      fetchListReportVersions(subjectRecordId.value),
    ]);
    summary.value = s;
    versions.value = v.items ?? [];
  } catch {
    notification.error({ message: $t('ui.notification.operation_failed') });
  } finally {
    drawerApi.setState({ loading: false });
  }
}

// 受试信息：编号和筛查时间固定展示，其余基础字段有值才展示。
const subjectRows = computed(() => {
  const s = summary.value?.subject;
  if (!s) return [];
  const optionalRows = compactInfoRows([
    { key: 'name', label: $t('page.report.name'), value: s.name },
    { key: 'age', label: $t('page.dat.age'), value: s.age },
    {
      key: 'gender',
      label: $t('page.dat.gender'),
      value: genderDisplayText(s.gender),
    },
    { key: 'phone', label: $t('page.dat.phone'), value: s.phone },
    {
      key: 'acceptFollowUp',
      label: $t('page.dat.acceptFollowUp'),
      value: s.acceptFollowUp,
    },
  ]);
  return [
    {
      key: 'subjectNo',
      label: $t('page.report.subjectNo'),
      value: s.subjectNo,
    },
    ...optionalRows,
    {
      key: 'screenedAt',
      label: $t('page.report.screenedAt'),
      value: s.screenedAt,
    },
  ];
});

// XML 明细表格:表头 → antd 列定义(服务端下发,列键按序号生成)
function tableColumns(headers?: string[]) {
  return (headers ?? []).map((title, index) => ({
    title,
    dataIndex: `c${index}`,
    key: `c${index}`,
  }));
}

// XML 明细表格:行单元格 → antd 数据源(单元格已由服务端格式化)
function tableRows(rows?: { cells?: string[] }[]) {
  return (rows ?? []).map((row, index) => {
    const record: Record<string, string> = { key: String(index) };
    (row.cells ?? []).forEach((cell, col) => {
      record[`c${col}`] = cell;
    });
    return record;
  });
}

// 版本完成时间展示(非网格场景 dayjs 格式化,对齐 DEV 详情抽屉先例)
function fmtFinishedAt(value?: string) {
  return value ? dayjs(value).format('YYYY-MM-DD HH:mm:ss') : '—';
}

// 跳转 XML 报告检索并按本受试记录过滤(具名路由,同 DAT 范式,RD-06)
function handleViewInXml() {
  drawerApi.close();
  router.push({
    name: 'DeviceFileManagement',
    query: { subjectRecordId: String(subjectRecordId.value) },
  });
}

// 版本行操作透传父组件(0005 统一通道)
function handlePreview(row: screeningservicev1_RptReport) {
  emit('preview', row);
}
function handleDownload(row: screeningservicev1_RptReport) {
  emit('download', row);
}
</script>

<template>
  <Drawer :title="title" class="w-[720px]">
    <!-- 抬头:活动/场次/地点/旅程状态/最新版本 -->
    <a-descriptions v-if="summary?.header" :column="2" bordered size="small">
      <a-descriptions-item :label="$t('page.report.text.activity')" :span="2">
        {{ summary.header.activityName }}({{ summary.header.sessionRange }})
      </a-descriptions-item>
      <a-descriptions-item :label="$t('page.report.text.place')">
        {{ summary.header.placeName }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('page.report.journeyStatus')">
        <a-tag
          :color="datJourneyStatusToColor(summary.header.journeyStatus as any)"
        >
          {{ datJourneyStatusToName(summary.header.journeyStatus as any) }}
        </a-tag>
        <span class="ml-2">
          {{ $t('page.report.text.latestVersion') }}:
          {{
            summary.header.latestVersion || $t('page.report.text.notGenerated')
          }}
        </span>
      </a-descriptions-item>
    </a-descriptions>

    <a-tabs class="mt-3">
      <!-- 一、受试信息 -->
      <a-tab-pane key="subject" :tab="$t('page.report.tabs.subject')">
        <a-descriptions :column="1" bordered size="small">
          <a-descriptions-item
            v-for="row in subjectRows"
            :key="row.key"
            :label="row.label"
          >
            {{ row.value }}
          </a-descriptions-item>
        </a-descriptions>
      </a-tab-pane>

      <!-- 二、问卷信息(无答卷=暂无数据) -->
      <a-tab-pane key="survey" :tab="$t('page.report.tabs.survey')">
        <a-empty
          v-if="!summary?.survey"
          :description="$t('page.report.text.empty')"
        />
        <template v-else>
          <a-descriptions :column="1" bordered size="small">
            <a-descriptions-item
              v-for="(qa, idx) in summary.survey.items ?? []"
              :key="idx"
              :label="`${idx + 1}. ${qa.title}`"
            >
              {{ qa.label || qa.value || '—' }}
            </a-descriptions-item>
          </a-descriptions>
          <a-descriptions :column="3" bordered class="mt-2" size="small">
            <a-descriptions-item :label="$t('page.report.text.totalScore')">
              {{ summary.survey.totalScore }}
            </a-descriptions-item>
            <a-descriptions-item :label="$t('page.report.text.levelName')">
              {{ summary.survey.levelName }}
            </a-descriptions-item>
            <a-descriptions-item :label="$t('page.report.text.advice')">
              {{ summary.survey.advice }}
            </a-descriptions-item>
          </a-descriptions>
        </template>
      </a-tab-pane>

      <!-- 三、XML 数据详情(无关联文件或全部文件无解析结果=暂无数据) -->
      <a-tab-pane key="test" :tab="$t('page.report.tabs.test')">
        <!-- 跳转 XML 检索按记录过滤(RD-06 具名路由) -->
        <div class="mb-2 flex justify-end">
          <a-button size="small" type="link" @click="handleViewInXml">
            {{ $t('page.report.action.viewInXml') }}
          </a-button>
        </div>
        <a-empty
          v-if="!summary?.test?.files?.length"
          :description="$t('page.report.text.empty')"
        />
        <template v-else>
          <!-- 逐设备文件成节 -->
          <a-card
            v-for="file in summary.test.files"
            :key="file.deviceFileId"
            class="mb-3"
            size="small"
          >
            <template #title>
              <span class="text-sm">{{ file.fileName }}</span>
            </template>
            <template #extra>
              <span class="text-muted-foreground text-xs">
                {{ file.deviceName }} ｜ {{ file.measuredAt }}
              </span>
            </template>

            <OtoscopyReportView
              v-if="file.otoscopy"
              :reports="[file.otoscopy]"
              class="mb-3"
              compact
            />

            <!-- 节内逐测量 Action -->
            <div
              v-for="(action, index) in file.actions ?? []"
              :key="index"
              class="mb-3 last:mb-0"
            >
              <a-space class="mb-1" wrap>
                <a-tag color="blue">{{ action.categoryName }}</a-tag>
                <span class="text-xs">{{ action.dataType }}</span>
                <span class="text-muted-foreground text-xs">
                  {{ action.actionTime }}
                </span>
              </a-space>
              <!-- 兜底说明:无结构化明细或解析不可读 -->
              <div
                v-if="action.note"
                class="text-muted-foreground mb-1 text-xs"
              >
                {{ action.note }}
              </div>
              <AudiogramChart
                v-if="action.audiogram?.curves?.length"
                :curves="toAudiogramCurves(action.audiogram.curves)"
                class="mb-2"
              />
              <!-- 明细表:表头与行由服务端下发,前端通用渲染 -->
              <div
                v-for="(table, tIndex) in action.tables ?? []"
                :key="tIndex"
                class="mb-2 last:mb-0"
              >
                <div class="text-muted-foreground mb-1 text-xs">
                  {{ table.title }}
                </div>
                <a-table
                  :columns="tableColumns(table.headers)"
                  :data-source="tableRows(table.rows)"
                  :pagination="false"
                  size="small"
                />
              </div>
            </div>
          </a-card>
        </template>
      </a-tab-pane>

      <!-- 四、PDF 版本(快照提示 + 逐版本预览/下载) -->
      <a-tab-pane key="versions" :tab="$t('page.report.tabs.versions')">
        <a-alert
          :message="$t('page.report.text.snapshotHint')"
          class="mb-2"
          show-icon
          type="warning"
        />
        <a-table
          :columns="[
            { title: $t('page.report.version'), key: 'version', width: 70 },
            { title: $t('ui.table.status'), key: 'status', width: 100 },
            { title: $t('page.report.trigger'), key: 'trigger', width: 80 },
            {
              title: $t('page.report.finishedAt'),
              dataIndex: 'finishedAt',
              key: 'finishedAt',
              width: 150,
            },
            {
              title: $t('page.report.errorMessage'),
              dataIndex: 'errorMessage',
              ellipsis: true,
            },
            { title: $t('ui.table.action'), key: 'action', width: 110 },
          ]"
          :data-source="versions"
          :pagination="false"
          row-key="id"
          size="small"
        >
          <template #bodyCell="{ column, record }">
            <template v-if="column.key === 'version'">
              v{{ record.version }}
            </template>
            <template v-else-if="column.key === 'status'">
              <a-tag :color="reportStatusToColor(record.status)">
                {{ reportStatusToName(record.status) }}
              </a-tag>
            </template>
            <template v-else-if="column.key === 'trigger'">
              {{ reportTriggerToName(record.triggerType) }}
            </template>
            <template v-else-if="column.key === 'finishedAt'">
              {{ fmtFinishedAt(record.finishedAt) }}
            </template>
            <template v-else-if="column.key === 'action'">
              <template v-if="record.status === 'SUCCEEDED'">
                <a-button
                  size="small"
                  type="link"
                  @click="handlePreview(record)"
                >
                  {{ $t('page.report.action.preview') }}
                </a-button>
                <a-button
                  size="small"
                  type="link"
                  @click="handleDownload(record)"
                >
                  {{ $t('page.report.action.download') }}
                </a-button>
              </template>
            </template>
          </template>
        </a-table>
      </a-tab-pane>
    </a-tabs>
  </Drawer>
</template>
