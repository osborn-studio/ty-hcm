<script lang="ts" setup>
import type { VbenFormProps } from '@vben/common-ui';

import type { VxeGridProps } from '#/adapter/vxe-table';
import type { actservicev1_Activity as Activity } from '#/api';

import { h } from 'vue';

import { Page, useVbenDrawer, useVbenModal } from '@vben/common-ui';
import {
  LucideBuilding,
  LucideCirclePlay,
  LucideCircleStop,
  LucideFilePenLine,
  LucideQrCode,
  LucideTicket,
  LucideTrash2,
} from '@vben/icons';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  activityStatusList,
  activityStatusToColor,
  activityStatusToName,
  fetchListActivities,
  PaginationQuery,
  useCloseActivity,
  useDeleteActivity,
  usePublishActivity,
} from '#/api';

import ActivityCouponsDrawer from './activity-coupons-drawer.vue';
import ActivityDrawer from './activity-drawer.vue';
import ActivityQrcodeModal from './activity-qrcode-modal.vue';
import ActivityStoresDrawer from './activity-stores-drawer.vue';

const { mutateAsync: deleteActivity } = useDeleteActivity();
const { mutateAsync: publishActivity } = usePublishActivity();
const { mutateAsync: closeActivity } = useCloseActivity();

// 搜索表单：name 模糊 + status 多选 + 场次区间
const formOptions: VbenFormProps = {
  collapsed: false,
  showCollapseButton: false,
  submitOnEnter: true,
  schema: [
    {
      component: 'Input',
      fieldName: 'name',
      label: '活动名称',
      componentProps: { placeholder: '输入活动名称', allowClear: true },
    },
    {
      component: 'Select',
      fieldName: 'status',
      label: '状态',
      componentProps: {
        options: activityStatusList,
        placeholder: '选择状态',
        allowClear: true,
        mode: 'multiple',
      },
    },
  ],
};

// 表格列
const gridOptions: VxeGridProps<Activity> = {
  toolbarConfig: { custom: true, refresh: true, zoom: true },
  pagerConfig: {},
  rowConfig: { isHover: true },
  height: 'auto',
  stripe: true,
  proxyConfig: {
    ajax: {
      query: async ({ page }, formValues) => {
        // status 多选拼接逗号分隔串
        const fv: Record<string, any> = { ...formValues };
        if (Array.isArray(fv.status)) fv.status = fv.status.join(',');
        return await fetchListActivities(
          new PaginationQuery({
            paging: { page: page.currentPage, pageSize: page.pageSize },
            formValues: fv,
            orderBy: ['-created_at'],
          }),
        );
      },
    },
  },
  columns: [
    { title: '活动编码', field: 'code', width: 140 },
    { title: '活动名称', field: 'name', minWidth: 160 },
    {
      title: '场次开始',
      field: 'startDate',
      formatter: 'formatDateTime',
      width: 130,
    },
    {
      title: '场次结束',
      field: 'endDate',
      formatter: 'formatDateTime',
      width: 130,
    },
    { title: '状态', field: 'status', width: 90, slots: { default: 'status' } },
    {
      title: '操作',
      field: 'action',
      fixed: 'right',
      slots: { default: 'action' },
      width: 260,
    },
  ],
};

const [Grid, gridApi] = useVbenVxeGrid({ gridOptions, formOptions });
const [Drawer, drawerApi] = useVbenDrawer({
  connectedComponent: ActivityDrawer,
  onOpenChange(isOpen) {
    if (!isOpen) gridApi.reload();
  },
});
const [QrModal, qrModalApi] = useVbenModal({
  connectedComponent: ActivityQrcodeModal,
});
const [StoresDrawer, storesDrawerApi] = useVbenDrawer({
  connectedComponent: ActivityStoresDrawer,
});
const [CouponsDrawer, couponsDrawerApi] = useVbenDrawer({
  connectedComponent: ActivityCouponsDrawer,
});

function handleCreate() {
  drawerApi.setData({ create: true });
  drawerApi.open();
}
function handleEdit(row: Activity) {
  drawerApi.setData({ create: false, row });
  drawerApi.open();
}
function handleQrCode(row: Activity) {
  qrModalApi.setData({ id: row.id });
  qrModalApi.open();
}
function handleStores(row: Activity) {
  storesDrawerApi.setData({ activityId: row.id, status: row.status });
  storesDrawerApi.open();
}
function handleCoupons(row: Activity) {
  couponsDrawerApi.setData({ activityId: row.id });
  couponsDrawerApi.open();
}

async function handlePublish(row: Activity) {
  try {
    await publishActivity({ id: row.id });
    notification.success({ message: '发布成功' });
    await gridApi.reload();
  } catch (error) {
    notification.error({ message: (error as any)?.message || '发布失败' });
  }
}
async function handleClose(row: Activity) {
  try {
    await closeActivity({ id: row.id });
    notification.success({ message: '关闭成功' });
    await gridApi.reload();
  } catch (error) {
    notification.error({ message: (error as any)?.message || '关闭失败' });
  }
}
async function handleDelete(row: Activity) {
  try {
    await deleteActivity({ id: row.id });
    notification.success({ message: '删除成功' });
    await gridApi.reload();
  } catch (error) {
    notification.error({ message: (error as any)?.message || '删除失败' });
  }
}
</script>

<template>
  <Page auto-content-height>
    <Grid table-title="听筛活动管理">
      <template #toolbar-tools>
        <a-button class="mr-2" type="primary" @click="handleCreate">
          新建活动
        </a-button>
      </template>
      <template #status="{ row }">
        <a-tag :color="activityStatusToColor(row.status)">
          {{ activityStatusToName(row.status) }}
        </a-tag>
      </template>
      <template #action="{ row }">
        <div class="flex items-center justify-center gap-0.5">
          <!-- 纯图标按钮统一用 a-tooltip 包裹给出中文提示；带确认气泡的按钮嵌套序为 popconfirm→tooltip→button -->
          <a-tooltip title="编辑">
            <a-button
              type="link"
              :icon="h(LucideFilePenLine)"
              @click.stop="handleEdit(row)"
            />
          </a-tooltip>
          <a-popconfirm
            v-if="row.status === 'DRAFT'"
            title="发布后活动对外可见，场次/问卷/组合将锁定不可改。确认发布？"
            @confirm="handlePublish(row)"
          >
            <a-tooltip title="发布">
              <a-button type="link" :icon="h(LucideCirclePlay)" />
            </a-tooltip>
          </a-popconfirm>
          <a-tooltip
            v-if="['PUBLISHED', 'IN_PROGRESS'].includes(row.status)"
            title="活动二维码"
          >
            <a-button
              type="link"
              :icon="h(LucideQrCode)"
              @click.stop="handleQrCode(row)"
            />
          </a-tooltip>
          <a-popconfirm
            v-if="['PUBLISHED', 'IN_PROGRESS'].includes(row.status)"
            title="关闭后活动二维码立即失效且无法恢复，确认关闭？"
            @confirm="handleClose(row)"
          >
            <a-tooltip title="关闭活动">
              <a-button type="link" :icon="h(LucideCircleStop)" />
            </a-tooltip>
          </a-popconfirm>
          <a-tooltip title="关联门店">
            <a-button
              type="link"
              :icon="h(LucideBuilding)"
              @click.stop="handleStores(row)"
            />
          </a-tooltip>
          <a-tooltip title="优惠券">
            <a-button
              type="link"
              :icon="h(LucideTicket)"
              @click.stop="handleCoupons(row)"
            />
          </a-tooltip>
          <a-popconfirm
            v-if="row.status === 'DRAFT'"
            title="确认删除？"
            @confirm="handleDelete(row)"
          >
            <a-tooltip title="删除">
              <a-button danger type="link" :icon="h(LucideTrash2)" />
            </a-tooltip>
          </a-popconfirm>
        </div>
      </template>
    </Grid>
    <Drawer /><QrModal /><StoresDrawer /><CouponsDrawer />
  </Page>
</template>
