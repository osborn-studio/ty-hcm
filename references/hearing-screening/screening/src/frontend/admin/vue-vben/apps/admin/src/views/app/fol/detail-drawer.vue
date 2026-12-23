<!--
  FOL 受试者详情抽屉（任务 0005 + 计划 856695 任务 0002）
  FOL-02：基本信息 + 问卷结论 + 旅程状态 + 预约信息 + 回访历史 + 检测报告入口 + writable 标记
  R-FOL-04 闭合：检测报告复用报告域 ReportDetailDrawer + PdfPreviewModal；问卷结论由后端 QUE 答卷注入。
-->
<script lang="ts" setup>
import type { SubjectJourneyDetail } from '#/api';

import { ref } from 'vue';
import { useVbenDrawer, useVbenModal } from '@vben/common-ui';
import { notification } from 'ant-design-vue';
import dayjs from 'dayjs';
import {
  appointmentSlotToName,
  downloadReportPdf,
  fetchFollowup,
  followUpResultToName,
  journeyStatusToColor,
  journeyStatusToName,
  verifyCodeStatusToColor,
  verifyCodeStatusToName,
} from '#/api';

// 报告域组件（复用，闭合 R-FOL-04）
import ReportDetailDrawer from '../report/pdf/report-detail-drawer.vue';
import PdfPreviewModal from '../report/pdf/pdf-preview-modal.vue';

const detail = ref<SubjectJourneyDetail | null>(null);
const loading = ref(false);
// 受试记录 ID（报告抽屉同键 subjectRecordId）
const subjectRecordId = ref<number>(0);

const [Drawer, drawerApi] = useVbenDrawer({
  footer: false,
  onOpenChange(isOpen) {
    if (!isOpen) {
      detail.value = null;
      subjectRecordId.value = 0;
      return;
    }
    const data = drawerApi.getData<{ subjectRecordId: number }>();
    if (data?.subjectRecordId) {
      subjectRecordId.value = data.subjectRecordId;
      loadDetail(data.subjectRecordId);
    }
  },
});

// 加载受试者详情（命令式 fetch，禁缓存保证乐观锁最新）
async function loadDetail(id: number) {
  loading.value = true;
  try {
    detail.value = await fetchFollowup({ subjectRecordId: id });
  } catch {
    detail.value = null;
  } finally {
    loading.value = false;
  }
}

// ============ 检测报告（复用报告域 ReportDetailDrawer + PdfPreviewModal，R-FOL-04） ============
const [ReportDrawer, reportDrawerApi] = useVbenDrawer({
  connectedComponent: ReportDetailDrawer,
});
const [PreviewModal, previewModalApi] = useVbenModal({
  connectedComponent: PdfPreviewModal,
});

// 查看检测报告（跳转报告域详情，默认最新版本；未生成由报告域自洽降级，FOL-R25）
// ⚠️ ID 语义对齐：报告域 subjectRecordId = sys_dat_subjects.id（受试者主键），
// 而 FOL 抽屉入参 subjectRecordId = sys_fol_subject_journeys.id（旅程主键，二者不同），
// 故取 detail.journey.subjectId（= sys_dat_subjects.id）传入，避免报告接口 404。
function handleViewReport() {
  const subjectId = detail.value?.journey?.subjectId;
  if (!subjectId) return;
  reportDrawerApi.setData({ subjectRecordId: subjectId });
  reportDrawerApi.open();
}

// 预览弹窗（承接 ReportDetailDrawer 版本区冒泡的 preview 事件）
function openPreview(reportId?: number, fileName?: string) {
  if (!reportId) return;
  previewModalApi.setData({ reportId, fileName: fileName ?? '' });
  previewModalApi.open();
}

// 下载（失败优先透出后端文案）
async function handleDownload(reportId?: number, fileName?: string) {
  if (!reportId) return;
  try {
    await downloadReportPdf(reportId, fileName ?? `report_${reportId}.pdf`);
  } catch (error: any) {
    notification.error({
      message: error?.message ?? '报告下载失败',
    });
  }
}

// ReportDetailDrawer 版本区事件（report 对象含 id/fileName）
function handleVersionPreview(report: any) {
  openPreview(report?.id, report?.fileName);
}
function handleVersionDownload(report: any) {
  handleDownload(report?.id, report?.fileName);
}

// 问卷结论随访路线文案（conclusion.nextRoute: good/doctor）
function nextRouteToName(route?: string): string {
  if (route === 'good') return '良好（常规随访）';
  if (route === 'doctor') return '医生（转诊）';
  return route ?? '-';
}

// 预约时间格式化（wellKnownTimestamp = RFC 3339 字符串）
function formatDateTime(ts?: string): string {
  if (!ts) return '-';
  return dayjs(ts).format('YYYY-MM-DD');
}
</script>

<template>
  <Drawer title="受试者详情" class="w-[640px]">
    <div class="space-y-6 p-4">
      <!-- 基本信息 -->
      <a-descriptions title="基本信息" :column="2" bordered size="small">
        <a-descriptions-item label="HS 编号">{{ detail?.subjectNo ?? '-' }}</a-descriptions-item>
        <a-descriptions-item label="手机号">{{ detail?.phone ?? '-' }}</a-descriptions-item>
        <a-descriptions-item label="旅程状态">
          <a-tag v-if="detail?.journey?.journeyStatus" :color="journeyStatusToColor(detail.journey.journeyStatus)">
            {{ journeyStatusToName(detail.journey.journeyStatus) }}
          </a-tag>
          <span v-else>-</span>
        </a-descriptions-item>
        <a-descriptions-item label="结束原因">{{ detail?.journey?.endReason ?? '-' }}</a-descriptions-item>
        <a-descriptions-item label="可操作" v-if="detail?.writable">
          <a-tag color="green">可回访操作</a-tag>
        </a-descriptions-item>
      </a-descriptions>

      <!-- 问卷结论（QUE 答卷注入，FOL-R24；有答卷时展示） -->
      <a-descriptions
        v-if="detail?.conclusion"
        title="问卷结论"
        :column="1"
        bordered
        size="small"
      >
        <a-descriptions-item label="等级">{{ detail.conclusion.levelName || '-' }}</a-descriptions-item>
        <a-descriptions-item label="随访路线">{{ nextRouteToName(detail.conclusion.nextRoute) }}</a-descriptions-item>
        <a-descriptions-item label="建议">{{ detail.conclusion.advice || '-' }}</a-descriptions-item>
      </a-descriptions>

      <!-- 预约信息 -->
      <a-descriptions title="预约信息" :column="2" bordered size="small" v-if="detail?.journey?.appointedStoreId">
        <a-descriptions-item label="预约门店">{{ detail.appointedStoreName ?? '-' }}</a-descriptions-item>
        <a-descriptions-item label="预约时间">{{ formatDateTime(detail.journey.appointmentTime) }}</a-descriptions-item>
        <a-descriptions-item label="预约时间段">{{ appointmentSlotToName(detail.journey.appointmentSlot) }}</a-descriptions-item>
        <a-descriptions-item label="核销码状态">
          <a-tag :color="verifyCodeStatusToColor(detail.journey.verifyCodeStatus)">
            {{ verifyCodeStatusToName(detail.journey.verifyCodeStatus) }}
          </a-tag>
        </a-descriptions-item>
      </a-descriptions>

      <!-- 回访历史 -->
      <div>
        <h3 class="mb-3 text-base font-medium">回访历史</h3>
        <a-empty v-if="!detail?.followUps?.length" description="暂无回访记录" />
        <a-timeline v-else>
          <a-timeline-item v-for="(fu, i) in detail.followUps" :key="i">
            <template #label>
              <span class="text-sm text-gray-500">{{ formatDateTime(fu.operatedAt) }}</span>
            </template>
            <div class="space-y-1">
              <div>
                <a-tag :color="followUpResultToName(fu.resultType) === '愿意到店' ? 'green' : followUpResultToName(fu.resultType) === '不愿到店' ? 'red' : 'default'">
                  {{ followUpResultToName(fu.resultType) }}
                </a-tag>
                <span v-if="fu.terminateReason" class="ml-2 text-gray-600">{{ fu.terminateReason }}</span>
                <span v-if="fu.reopenReason" class="ml-2 text-gray-600">{{ fu.reopenReason }}</span>
              </div>
              <div v-if="fu.remark" class="text-sm text-gray-500">{{ fu.remark }}</div>
            </div>
          </a-timeline-item>
        </a-timeline>
      </div>

      <!-- 检测报告入口（跳转报告域预览，默认最新版本，FOL-R25；未生成由报告域降级提示） -->
      <div v-if="detail" class="flex items-center justify-between rounded bg-gray-50 p-3">
        <span class="text-sm text-gray-600">检测报告（默认最新版本）</span>
        <a-button type="link" @click="handleViewReport">查看检测报告</a-button>
      </div>
    </div>

    <!-- 报告域嵌套抽屉/弹窗（承接预览/下载事件） -->
    <ReportDrawer @download="handleVersionDownload" @preview="handleVersionPreview" />
    <PreviewModal />
  </Drawer>
</template>
