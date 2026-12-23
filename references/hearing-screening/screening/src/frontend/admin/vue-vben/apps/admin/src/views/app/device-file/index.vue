<script lang="ts" setup>
import type { VbenFormProps } from '@vben/common-ui';

import type { VxeGridProps } from '#/adapter/vxe-table';

import { computed, h, reactive, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { Page, useVbenDrawer, useVbenModal } from '@vben/common-ui';
import {
  LucideDownload,
  LucideInfo,
  LucideLink,
  LucideRefreshCw,
} from '@vben/icons';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';
import dayjs from 'dayjs';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  type screeningservicev1_DeviceFile as DeviceFile,
  deviceFileStatusList,
  deviceFileStatusToColor,
  deviceFileStatusToName,
  downloadDeviceFile,
  fetchListDeviceFiles,
  formatDeviceFileSize,
  PaginationQuery,
  useReparseDeviceFile,
} from '#/api';

import AssociateModal from './associate-modal.vue';
import DetailDrawer from './detail-drawer.vue';

const { mutateAsync: reparseDeviceFile } = useReparseDeviceFile();

// 重解析为异步语义：提交成功后延时刷新列表（契约 §3.6）
const REPARSE_RELOAD_DELAY_MS = 4000;

// DAT 行内跳转预置过滤（计划 555193 任务 0008,AC-17）:
// 读取 ?subjectRecordId= 合并等值过滤;非法值忽略;清除即回全量
const route = useRoute();
const router = useRouter();
const subjectRecordFilter = computed(() => {
  const v = Number(route.query.subjectRecordId);
  return Number.isInteger(v) && v > 0 ? v : undefined;
});

// 清除受试记录过滤（回全量列表）
function clearSubjectFilter() {
  router.replace({ query: {} });
}

const formOptions: VbenFormProps = {
  collapsed: false,
  showCollapseButton: false,
  submitOnEnter: true,
  schema: [
    {
      component: 'Select',
      fieldName: 'status',
      label: $t('ui.table.status'),
      componentProps: {
        options: deviceFileStatusList,
        placeholder: $t('ui.placeholder.select'),
        allowClear: true,
        showSearch: true,
        filterOption: (input: string, option: any) =>
          option.label.toLowerCase().includes(input.toLowerCase()),
      },
    },
    {
      component: 'Input',
      fieldName: 'deviceName',
      label: $t('page.deviceFile.deviceName'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'Input',
      fieldName: 'patientClientId',
      label: $t('page.deviceFile.patientClientId'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'RangePicker',
      fieldName: 'createdAt',
      label: $t('page.deviceFile.receivedAt'),
      componentProps: {
        showTime: true,
        allowClear: true,
        presets: [
          {
            label: $t('ui.dateRange.today'),
            value: [dayjs().startOf('day'), dayjs().endOf('day')],
          },
          {
            label: $t('ui.dateRange.thisWeek'),
            value: [dayjs().startOf('week'), dayjs().endOf('week')],
          },
          {
            label: $t('ui.dateRange.thisMonth'),
            value: [dayjs().startOf('month'), dayjs().endOf('month')],
          },
        ],
      },
    },
  ],
};

const gridOptions: VxeGridProps<DeviceFile> = {
  toolbarConfig: { custom: true, export: true, refresh: true, zoom: true },
  exportConfig: {},
  pagerConfig: {},
  rowConfig: { isHover: true },
  height: 'auto',
  stripe: true,
  proxyConfig: {
    ajax: {
      query: async ({ page }, formValues) => {
        // RangePicker 值为 [dayjs, dayjs]，手动拆为契约的 created_at__gte/__lte（RFC3339）
        let createdAtGte: string | undefined;
        let createdAtLte: string | undefined;
        const range = formValues?.createdAt;
        if (Array.isArray(range) && range.length === 2) {
          createdAtGte = dayjs(range[0]).toISOString();
          createdAtLte = dayjs(range[1]).toISOString();
        }

        const result = await fetchListDeviceFiles(
          new PaginationQuery({
            paging: { page: page.currentPage, pageSize: page.pageSize },
            formValues: {
              status: formValues?.status,
              device_name: formValues?.deviceName,
              patient_client_id__icontains: formValues?.patientClientId,
              created_at__gte: createdAtGte,
              created_at__lte: createdAtLte,
              // DAT 行内跳转的受试记录过滤（query 参数存在时生效）
              subject_record_id: subjectRecordFilter.value,
            },
            orderBy: ['-created_at'],
          }),
        );

        // total 为 uint64 JSON string，转 number 供分页器使用
        return {
          items: result.items ?? [],
          total: Number(result.total ?? 0),
        };
      },
    },
  },
  columns: [
    { type: 'seq', width: 50 },
    {
      title: $t('page.deviceFile.fileName'),
      field: 'fileName',
      minWidth: 220,
      align: 'left',
      showOverflow: 'tooltip',
    },
    {
      title: $t('page.deviceFile.deviceName'),
      field: 'deviceName',
      width: 110,
    },
    {
      title: $t('page.deviceFile.patientClientId'),
      field: 'patientClientId',
      width: 130,
    },
    {
      title: $t('page.deviceFile.patientName'),
      field: 'patientName',
      width: 90,
    },
    {
      title: $t('ui.table.status'),
      field: 'status',
      slots: { default: 'status' },
      width: 95,
    },
    {
      title: $t('page.deviceFile.fileSize'),
      field: 'fileSize',
      slots: { default: 'fileSize' },
      width: 90,
    },
    {
      title: $t('page.deviceFile.receivedAt'),
      field: 'createdAt',
      formatter: 'formatDateTime',
      width: 140,
    },
    {
      title: $t('ui.table.action'),
      field: 'action',
      fixed: 'right',
      slots: { default: 'action' },
      width: 160,
    },
  ],
};

const [Grid, gridApi] = useVbenVxeGrid({ gridOptions, formOptions });

// 过滤参数变化（同页二次跳转/清除）即刷新列表
watch(subjectRecordFilter, () => {
  gridApi.reload();
});

const [Drawer, drawerApi] = useVbenDrawer({
  connectedComponent: DetailDrawer,
});

const [Modal, modalApi] = useVbenModal({
  connectedComponent: AssociateModal,
  onOpenChange(isOpen: boolean) {
    // 关联成功关闭后刷新列表，行内状态同步为已关联
    if (!isOpen) {
      gridApi.reload();
    }
  },
});

// 下载中的行 ID 集合（按钮 loading 态）
const downloadingIds = reactive(new Set<number>());

// 关联仅 pending_assoc/associated 可用（契约 §1.3 操作可用性矩阵）
function canAssociate(row: DeviceFile) {
  return row.status === 'pending_assoc' || row.status === 'associated';
}

function handleDetail(row: DeviceFile) {
  drawerApi.setData({ row });
  drawerApi.open();
}

function handleAssociate(row: DeviceFile) {
  modalApi.setData({ row });
  modalApi.open();
}

async function handleDownload(row: DeviceFile) {
  const id = row.id as number;
  downloadingIds.add(id);
  try {
    await downloadDeviceFile(id, row.fileName ?? '');
  } catch (error: any) {
    notification.error({
      message: error?.message ?? $t('page.deviceFile.download.failed'),
    });
  } finally {
    downloadingIds.delete(id);
  }
}

async function handleReparse(row: DeviceFile) {
  try {
    await reparseDeviceFile({ id: row.id as number });
    notification.success({
      message: $t('page.deviceFile.reparse.submitted'),
    });
    setTimeout(() => {
      gridApi.reload();
    }, REPARSE_RELOAD_DELAY_MS);
  } catch (error: any) {
    notification.error({
      message: error?.message ?? $t('ui.notification.update_failed'),
    });
  }
}
</script>

<template>
  <Page auto-content-height>
    <!-- DAT 行内跳转过滤提示条（可清除,AC-17） -->
    <a-alert
      v-if="subjectRecordFilter"
      :message="`${$t('page.deviceFile.subjectFilterTip')} #${subjectRecordFilter}`"
      class="mb-2"
      show-icon
      type="info"
    >
      <template #action>
        <a-button size="small" @click="clearSubjectFilter">
          {{ $t('page.deviceFile.clearFilter') }}
        </a-button>
      </template>
    </a-alert>
    <Grid :table-title="$t('page.deviceFile.moduleName')">
      <template #status="{ row }">
        <a-tooltip
          v-if="row.status === 'parse_failed' && row.parseError"
          :title="row.parseError"
        >
          <a-tag :color="deviceFileStatusToColor(row.status)">
            {{ deviceFileStatusToName(row.status) }}
          </a-tag>
        </a-tooltip>
        <a-tag v-else :color="deviceFileStatusToColor(row.status)">
          {{ deviceFileStatusToName(row.status) }}
        </a-tag>
      </template>
      <template #fileSize="{ row }">
        {{ formatDeviceFileSize(row.fileSize) }}
      </template>
      <template #action="{ row }">
        <a-tooltip :title="$t('page.deviceFile.button.detail')">
          <a-button
            type="link"
            :icon="h(LucideInfo)"
            @click.stop="handleDetail(row)"
          />
        </a-tooltip>
        <a-tooltip :title="$t('page.deviceFile.button.download')">
          <a-button
            type="link"
            :icon="h(LucideDownload)"
            :loading="downloadingIds.has(row.id)"
            @click.stop="handleDownload(row)"
          />
        </a-tooltip>
        <a-tooltip :title="$t('page.deviceFile.button.associate')">
          <a-button
            type="link"
            :disabled="!canAssociate(row)"
            :icon="h(LucideLink)"
            @click.stop="handleAssociate(row)"
          />
        </a-tooltip>
        <a-popconfirm
          :cancel-text="$t('ui.button.cancel')"
          :ok-text="$t('ui.button.ok')"
          :title="$t('page.deviceFile.reparse.confirm')"
          @confirm="handleReparse(row)"
        >
          <a-tooltip :title="$t('page.deviceFile.button.reparse')">
            <a-button type="link" :icon="h(LucideRefreshCw)" />
          </a-tooltip>
        </a-popconfirm>
      </template>
    </Grid>
    <Drawer />
    <Modal />
  </Page>
</template>
