<script lang="ts" setup>
import type { VbenFormProps } from '@vben/common-ui';

import type { VxeGridProps } from '#/adapter/vxe-table';
import type { storeservicev1_Store as Store } from '#/api';

import { h } from 'vue';

import { Page, useVbenDrawer, useVbenModal } from '@vben/common-ui';
import { LucideFilePenLine, LucideQrCode, LucideTrash2 } from '@vben/icons';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchListStores,
  PaginationQuery,
  storeStatusList,
  storeStatusToColor,
  storeStatusToName,
  useDeleteStore,
} from '#/api';

import StoreDrawer from './store-drawer.vue';
import StoreQrcodeModal from './store-qrcode-modal.vue';

const { mutateAsync: deleteStore } = useDeleteStore();

// 搜索表单：keyword（名称/编码模糊）+ status（状态精确）——字段名即后端 query JSON 契约键
const formOptions: VbenFormProps = {
  collapsed: false,
  showCollapseButton: false,
  submitOnEnter: true,
  schema: [
    {
      component: 'Input',
      fieldName: 'keyword',
      label: $t('page.store.keyword'),
      componentProps: {
        placeholder: $t('page.store.keywordPlaceholder'),
        allowClear: true,
      },
    },
    {
      component: 'Select',
      fieldName: 'status',
      label: $t('page.store.status'),
      componentProps: {
        options: storeStatusList,
        placeholder: $t('ui.placeholder.select'),
        allowClear: true,
        showSearch: true,
        filterOption: (input: string, option: any) =>
          option.label.toLowerCase().includes(input.toLowerCase()),
      },
    },
  ],
};

// 表格列（STO-R14：编码/名称/地址合并/电话/状态/最近更新时间/操作）
const gridOptions: VxeGridProps<Store> = {
  toolbarConfig: { custom: true, export: true, refresh: true, zoom: true },
  exportConfig: {},
  pagerConfig: {},
  rowConfig: { isHover: true },
  height: 'auto',
  stripe: true,
  proxyConfig: {
    ajax: {
      query: async ({ page }, formValues) => {
        // 显式按更新时间倒序（PaginationQuery 默认 -created_at 会覆盖后端默认，须改传 -updated_at）
        return await fetchListStores(
          new PaginationQuery({
            paging: { page: page.currentPage, pageSize: page.pageSize },
            formValues,
            orderBy: ['-updated_at'],
          }),
        );
      },
    },
  },
  columns: [
    { title: $t('page.store.code'), field: 'code', width: 110 },
    { title: $t('page.store.name'), field: 'name', minWidth: 140 },
    {
      title: $t('page.store.fullAddress'),
      field: 'address',
      minWidth: 220,
      align: 'left',
      showOverflow: 'tooltip',
      slots: { default: 'fullAddress' },
    },
    { title: $t('page.store.phone'), field: 'phone', width: 130 },
    {
      title: $t('page.store.status'),
      field: 'status',
      width: 90,
      slots: { default: 'status' },
    },
    {
      title: $t('page.store.updatedAt'),
      field: 'updatedAt',
      formatter: 'formatDateTime',
      width: 140,
    },
    {
      title: $t('ui.table.action'),
      field: 'action',
      fixed: 'right',
      slots: { default: 'action' },
      // 三个图标按钮（编辑/二维码/删除）宽度足够
      width: 140,
    },
  ],
};

const [Grid, gridApi] = useVbenVxeGrid({ gridOptions, formOptions });

// 新建/编辑抽屉：关闭时刷新列表
const [Drawer, drawerApi] = useVbenDrawer({
  connectedComponent: StoreDrawer,
  onOpenChange(isOpen: boolean) {
    if (!isOpen) gridApi.reload();
  },
});

// 打开新建抽屉
function handleCreate() {
  drawerApi.setData({ create: true });
  drawerApi.open();
}

// 打开编辑抽屉（行数据仅传 id，详情由抽屉内拉取以获取最新 version）
function handleEdit(row: Store) {
  drawerApi.setData({ create: false, row });
  drawerApi.open();
}

// 二维码弹窗
const [QrModal, qrModalApi] = useVbenModal({
  connectedComponent: StoreQrcodeModal,
});

// 打开二维码弹窗
function handleQrCode(row: Store) {
  qrModalApi.setData({ id: row.id as number });
  qrModalApi.open();
}

// 删除门店：服务端引用校验拦截时直接 toast 后端文案（STO-R32 不做前端预判）
async function handleDelete(row: Store) {
  try {
    await deleteStore(row.id as number);
    notification.success({ message: $t('ui.notification.delete_success') });
    await gridApi.reload();
  } catch (error) {
    notifyBusinessError(error, $t('ui.notification.delete_failed'));
  }
}

// 业务错误提示：优先透出后端 message（PRD §5.1 文案表），否则用通用失败文案
function notifyBusinessError(error: unknown, fallback: string) {
  const message = (error as { message?: string })?.message;
  notification.error({ message: message || fallback });
}
</script>

<template>
  <Page auto-content-height>
    <Grid :table-title="$t('menu.store.moduleName')">
      <template #toolbar-tools>
        <a-button class="mr-2" type="primary" @click="handleCreate">
          {{ $t('page.store.button.create') }}
        </a-button>
      </template>
      <template #fullAddress="{ row }">
        <!-- 省市区 + 详细地址合并展示（STO-R14） -->
        {{ row.province }}{{ row.city }}{{ row.district }}{{ row.address }}
      </template>
      <template #status="{ row }">
        <a-tag :color="storeStatusToColor(row.status)">
          {{ storeStatusToName(row.status) }}
        </a-tag>
      </template>
      <template #action="{ row }">
        <!-- flex 垂直居中：图标按钮的 SVG 基线在底边，inline 基线对齐会使各图标错位 -->
        <div class="flex items-center justify-center">
          <!-- 编辑 -->
          <a-button
            type="link"
            :icon="h(LucideFilePenLine)"
            @click.stop="handleEdit(row)"
          />
          <!-- 二维码 -->
          <a-button
            type="link"
            :icon="h(LucideQrCode)"
            @click.stop="handleQrCode(row)"
          />
          <!-- 删除（二次确认，PRD §5.1 文案） -->
          <a-popconfirm
            :cancel-text="$t('ui.button.cancel')"
            :ok-text="$t('ui.button.ok')"
            :title="$t('page.store.confirm.delete')"
            @confirm="handleDelete(row)"
          >
            <a-button danger type="link" :icon="h(LucideTrash2)" />
          </a-popconfirm>
        </div>
      </template>
    </Grid>
    <Drawer />
    <QrModal />
  </Page>
</template>
