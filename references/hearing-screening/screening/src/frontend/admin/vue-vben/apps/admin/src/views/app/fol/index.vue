<!--
  FOL 待回访名单页（任务 0004）
  路由：/fol/list
  权限：followup:list
-->
<script lang="ts" setup>
import type { VbenFormProps } from '@vben/common-ui';

import type { VxeGridProps } from '#/adapter/vxe-table';
import type { SubjectJourneyListItem } from '#/api';

import { h, ref, watch } from 'vue';

import { Page, useVbenDrawer, useVbenModal } from '@vben/common-ui';
import {
  LucideCircleStop,
  LucideInfo,
  LucideQrCode,
  LucideRefreshCw,
  LucideRotateCcw,
  LucideTicket,
  LucideUserRoundPen,
} from '@vben/icons';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchListFollowups,
  followUpResultToName,
  journeyStatusToColor,
  journeyStatusToName,
  PaginationQuery,
  useListActivities,
} from '#/api';

import FolCouponDrawer from './coupon-drawer.vue';
import FolDetailDrawer from './detail-drawer.vue';
import FolQrcodeModal from './qrcode-modal.vue';
import FolReopenDrawer from './reopen-drawer.vue';
import FolRescheduleDrawer from './reschedule-drawer.vue';
import FolTerminateDrawer from './terminate-drawer.vue';
import FolVisitDrawer from './visit-drawer.vue';

// 活动列表（供场次选择器）
const { data: activitiesData } = useListActivities(
  new PaginationQuery({ paging: { page: 1, pageSize: 100 } }),
);
// 场次选项（首次渲染时数据未返回，需响应式更新）
const activityOptions = ref<{ label: string; value: number | undefined }[]>([]);
watch(
  () => activitiesData.value?.items,
  (items) => {
    activityOptions.value = (items ?? []).map((a) => ({
      // 名称与编码均可能缺省，兜底空串保证选项 label 类型稳定
      label: a.name ?? a.code ?? '',
      value: a.id,
    }));
  },
  { immediate: true },
);

// 搜索表单：场次/关键字/状态/进入时间
const formOptions: VbenFormProps = {
  collapsed: false,
  showCollapseButton: false,
  submitOnEnter: true,
  schema: [
    {
      component: 'Select',
      fieldName: 'activityId',
      label: '场次',
      componentProps: {
        options: activityOptions.value,
        placeholder: '选择场次',
        allowClear: true,
      },
    },
    {
      component: 'Input',
      fieldName: 'keyword',
      label: '受试者编号',
      componentProps: { placeholder: '受试者编号', allowClear: true },
    },
    {
      component: 'Select',
      fieldName: 'status',
      label: '状态',
      componentProps: {
        options: [
          { label: '待回访', value: 'PENDING_FOLLOWUP' },
          { label: '已预约', value: 'APPOINTED' },
          { label: '已结束', value: 'ENDED' },
        ],
        placeholder: '选择状态',
        allowClear: true,
        mode: 'multiple',
      },
    },
  ],
};

// 表格列
const gridOptions: VxeGridProps<SubjectJourneyListItem> = {
  toolbarConfig: { custom: true, refresh: true, zoom: true },
  pagerConfig: {},
  rowConfig: { isHover: true },
  height: 'auto',
  stripe: true,
  proxyConfig: {
    ajax: {
      query: async ({ page }, formValues) => {
        const fv: Record<string, any> = { ...formValues };
        if (Array.isArray(fv.status)) fv.status = fv.status.join(',');
        return await fetchListFollowups(
          new PaginationQuery({
            paging: { page: page.currentPage, pageSize: page.pageSize },
            formValues: fv,
            orderBy: ['-enter_pending_followup_at'],
          }),
        );
      },
    },
  },
  columns: [
    { title: '受试者编号', field: 'subjectNo', minWidth: 130 },
    { title: '手机号', field: 'phone', minWidth: 120 },
    {
      title: '旅程状态',
      field: 'journeyStatus',
      minWidth: 100,
      slots: { default: 'status' },
    },
    {
      title: '最近回访',
      field: 'lastFollowupResult',
      minWidth: 100,
      formatter: ({ cellValue }: any) =>
        cellValue ? followUpResultToName(cellValue) : '-',
    },
    {
      title: '回访时间',
      field: 'lastFollowupAt',
      formatter: 'formatDateTime',
      minWidth: 150,
    },
    {
      title: '进入待回访',
      field: 'enterPendingFollowupAt',
      formatter: 'formatDateTime',
      minWidth: 150,
    },
    {
      title: '操作',
      field: 'action',
      fixed: 'right',
      slots: { default: 'action' },
      width: 200,
    },
  ],
};

const [Grid, gridApi] = useVbenVxeGrid({ gridOptions, formOptions });

// 场次选项加载完成后更新表单（VxeGrid 内部 watch formOptions 变化会同步到表单）
watch(activityOptions, () => {
  if (formOptions.schema?.[0]?.componentProps) {
    (formOptions.schema[0].componentProps as any).options =
      activityOptions.value;
  }
  gridApi.setState({ formOptions });
});
const [DetailDrawer, detailDrawerApi] = useVbenDrawer({
  connectedComponent: FolDetailDrawer,
  onOpenChange(isOpen) {
    if (!isOpen) gridApi.reload();
  },
});
const [VisitDrawer, visitDrawerApi] = useVbenDrawer({
  connectedComponent: FolVisitDrawer,
  onOpenChange(isOpen) {
    if (!isOpen) gridApi.reload();
  },
});
const [RescheduleDrawer, rescheduleDrawerApi] = useVbenDrawer({
  connectedComponent: FolRescheduleDrawer,
  onOpenChange(isOpen) {
    if (!isOpen) gridApi.reload();
  },
});
const [TerminateDrawer, terminateDrawerApi] = useVbenDrawer({
  connectedComponent: FolTerminateDrawer,
  onOpenChange(isOpen) {
    if (!isOpen) gridApi.reload();
  },
});
const [ReopenDrawer, reopenDrawerApi] = useVbenDrawer({
  connectedComponent: FolReopenDrawer,
  onOpenChange(isOpen) {
    if (!isOpen) gridApi.reload();
  },
});
const [CouponDrawer, couponDrawerApi] = useVbenDrawer({
  connectedComponent: FolCouponDrawer,
  onOpenChange(isOpen) {
    if (!isOpen) gridApi.reload();
  },
});
const [QrModal, qrModalApi] = useVbenModal({
  connectedComponent: FolQrcodeModal,
});

function handleDetail(row: SubjectJourneyListItem) {
  detailDrawerApi.setData({ subjectRecordId: row.subjectRecordId });
  detailDrawerApi.open();
}
function handleVisit(row: SubjectJourneyListItem) {
  visitDrawerApi.setData({ subjectRecordId: row.subjectRecordId, version: 0 });
  visitDrawerApi.open();
}
function handleReschedule(row: SubjectJourneyListItem) {
  rescheduleDrawerApi.setData({
    subjectRecordId: row.subjectRecordId,
    version: 0,
  });
  rescheduleDrawerApi.open();
}
function handleTerminate(row: SubjectJourneyListItem) {
  terminateDrawerApi.setData({
    subjectRecordId: row.subjectRecordId,
    version: 0,
  });
  terminateDrawerApi.open();
}
function handleReopen(row: SubjectJourneyListItem) {
  reopenDrawerApi.setData({ subjectRecordId: row.subjectRecordId, version: 0 });
  reopenDrawerApi.open();
}
function handleCoupon(row: SubjectJourneyListItem) {
  couponDrawerApi.setData({ subjectRecordId: row.subjectRecordId });
  couponDrawerApi.open();
}
function handleQrCode(row: SubjectJourneyListItem) {
  qrModalApi.setData({ subjectRecordId: row.subjectRecordId });
  qrModalApi.open();
}
</script>

<template>
  <Page auto-content-height>
    <Grid table-title="待回访名单">
      <template #status="{ row }">
        <a-tag :color="journeyStatusToColor(row.journeyStatus)">
          {{ journeyStatusToName(row.journeyStatus) }}
        </a-tag>
      </template>
      <template #action="{ row }">
        <div class="flex items-center justify-center gap-0.5">
          <!-- 纯图标按钮统一用 a-tooltip 包裹给出中文提示（原生 title 悬停延迟长且无样式，用户感知为无提示） -->
          <!-- 详情（所有状态） -->
          <a-tooltip title="详情">
            <a-button
              type="link"
              :icon="h(LucideInfo)"
              @click.stop="handleDetail(row)"
            />
          </a-tooltip>
          <!-- 回访（仅待回访） -->
          <a-tooltip
            v-if="row.journeyStatus === 'PENDING_FOLLOWUP'"
            title="回访"
          >
            <a-button
              type="link"
              :icon="h(LucideUserRoundPen)"
              @click.stop="handleVisit(row)"
            />
          </a-tooltip>
          <!-- 改期（仅已预约） -->
          <a-tooltip v-if="row.journeyStatus === 'APPOINTED'" title="改期">
            <a-button
              type="link"
              :icon="h(LucideRefreshCw)"
              @click.stop="handleReschedule(row)"
            />
          </a-tooltip>
          <!-- 终止（仅已预约） -->
          <a-tooltip v-if="row.journeyStatus === 'APPOINTED'" title="终止">
            <a-button
              type="link"
              :icon="h(LucideCircleStop)"
              @click.stop="handleTerminate(row)"
            />
          </a-tooltip>
          <!-- 重开（仅已结束） -->
          <a-tooltip v-if="row.journeyStatus === 'ENDED'" title="重开">
            <a-button
              type="link"
              :icon="h(LucideRotateCcw)"
              @click.stop="handleReopen(row)"
            />
          </a-tooltip>
          <!-- 优惠券（常驻，CV-R25：不随旅程状态隐藏） -->
          <a-tooltip title="优惠券">
            <a-button
              type="link"
              :icon="h(LucideTicket)"
              @click.stop="handleCoupon(row)"
            />
          </a-tooltip>
          <!-- 核销码（已预约/已核销） -->
          <a-tooltip
            v-if="['APPOINTED', 'VERIFIED'].includes(row.journeyStatus)"
            title="核销码"
          >
            <a-button
              type="link"
              :icon="h(LucideQrCode)"
              @click.stop="handleQrCode(row)"
            />
          </a-tooltip>
        </div>
      </template>
    </Grid>
    <DetailDrawer /><VisitDrawer /><RescheduleDrawer /><TerminateDrawer /><ReopenDrawer /><CouponDrawer /><QrModal />
  </Page>
</template>
