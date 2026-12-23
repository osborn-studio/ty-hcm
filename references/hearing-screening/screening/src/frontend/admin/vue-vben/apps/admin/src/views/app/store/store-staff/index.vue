<script lang="ts" setup>
import type { VbenFormProps } from '@vben/common-ui';

import type { VxeGridProps } from '#/adapter/vxe-table';

import { h, ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';
import { LucideFilePenLine, LucideTrash2 } from '@vben/icons';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchListStoreStaff,
  fetchListStores,
  PaginationQuery,
  storeStaffStatusToColor,
  storeStaffStatusToName,
  useDeleteStoreStaff,
} from '#/api';

import StoreStaffDrawer from './store-staff-drawer.vue';

const { mutateAsync: remove } = useDeleteStoreStaff();

// 门店名称映射（ID→名称）
const storeNameMap = ref<Map<number, string>>(new Map());

async function loadStoreNames() {
  const result = await fetchListStores(new PaginationQuery({}));
  for (const s of result.items ?? []) {
    storeNameMap.value.set(s.id!, s.name ?? '');
  }
}
loadStoreNames();

const formOptions: VbenFormProps = {
  collapsed: false,
  showCollapseButton: false,
  submitOnEnter: true,
  schema: [
    {
      component: 'Input',
      fieldName: 'keyword',
      label: '关键词',
      componentProps: {
        placeholder: '姓名/账号模糊搜索',
        allowClear: true,
      },
    },
    {
      component: 'ApiSelect',
      fieldName: 'storeId',
      label: '所属门店',
      componentProps: {
        showSearch: true,
        allowClear: true,
        placeholder: $t('ui.placeholder.select'),
        filterOption: (input: string, option: any) =>
          option.label.toLowerCase().includes(input.toLowerCase()),
        afterFetch: (data: any[]) =>
          data.map((item: any) => ({ label: item.name, value: item.id })),
        api: async () => {
          const result = await fetchListStores(new PaginationQuery({}));
          return result.items;
        },
      },
    },
  ],
};

const gridOptions: VxeGridProps = {
  toolbarConfig: { custom: true, refresh: true, zoom: true },
  pagerConfig: {},
  rowConfig: { isHover: true },
  height: 'auto',
  stripe: true,
  proxyConfig: {
    ajax: {
      query: async ({ page }, formValues) => {
        return await fetchListStoreStaff(
          new PaginationQuery({
            paging: { page: page.currentPage, pageSize: page.pageSize },
            formValues: { ...formValues, _t: Date.now() },
          }),
        );
      },
    },
  },
  columns: [
    {
      title: '姓名',
      field: 'name',
      minWidth: 120,
    },
    {
      title: '登录账号',
      field: 'username',
      minWidth: 140,
    },
    {
      title: '手机号',
      field: 'phone',
      minWidth: 120,
    },
    {
      title: '所属门店',
      field: 'storeName',
      minWidth: 160,
    },
    {
      title: '状态',
      field: 'status',
      width: 100,
      slots: { default: 'status' },
    },
    {
      title: '创建时间',
      field: 'createdAt',
      formatter: 'formatDateTime',
      width: 170,
    },
    {
      title: $t('ui.table.action'),
      field: 'action',
      fixed: 'right',
      slots: { default: 'action' },
      width: 130,
    },
  ],
};

const [Grid, gridApi] = useVbenVxeGrid({ gridOptions, formOptions });

const [Drawer, drawerApi] = useVbenDrawer({
  connectedComponent: StoreStaffDrawer,
  onOpenChange(isOpen: boolean) {
    if (!isOpen) {
      gridApi.reload();
      loadStoreNames();
    }
  },
});

function openDrawer(create: boolean, row?: any) {
  drawerApi.setData({ create, row });
  drawerApi.open();
}

function handleCreate() {
  openDrawer(true);
}

function handleEdit(row: any) {
  openDrawer(false, row);
}

async function handleDelete(row: any) {
  try {
    await remove({ id: row.id });
    notification.success({ message: $t('ui.notification.delete_success') });
    await gridApi.reload();
  } catch {
    notification.error({ message: $t('ui.notification.delete_failed') });
  }
}
</script>

<template>
  <Page auto-content-height>
    <Grid title="门店员工管理">
      <template #toolbar-tools>
        <a-button type="primary" @click="handleCreate">
          新增员工
        </a-button>
      </template>
      <template #status="{ row }">
        <a-tag :color="storeStaffStatusToColor(row.status)">
          {{ storeStaffStatusToName(row.status) }}
        </a-tag>
      </template>
      <template #action="{ row }">
        <a-button
          type="link"
          :icon="h(LucideFilePenLine)"
          @click.stop="handleEdit(row)"
        />
        <a-popconfirm
          cancel-text="取消"
          ok-text="确定"
          title="确定删除该员工吗？"
          @confirm="handleDelete(row)"
        >
          <a-button danger type="link" :icon="h(LucideTrash2)" />
        </a-popconfirm>
      </template>
    </Grid>
    <Drawer />
  </Page>
</template>
