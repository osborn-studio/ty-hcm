<script lang="ts" setup>
import type { VxeGridProps } from '#/adapter/vxe-table';

import { h } from 'vue';

import { Page, useVbenDrawer, type VbenFormProps } from '@vben/common-ui';
import { LucideFilePenLine, LucideTrash2 } from '@vben/icons';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  enableBoolToColor,
  enableBoolToName,
  fetchListTestTypes,
  PaginationQuery,
  type hearingtestservicev1_TestType as TestType,
  useDeleteTestTypes,
} from '#/api';
import { $t } from '#/locales';

import { bizErrMsg } from '../utils';
import TestTypeDrawer from './test-type-drawer.vue';

const { mutateAsync: deleteTestTypes } = useDeleteTestTypes();

// 搜索表单
const formOptions: VbenFormProps = {
  collapsed: false,
  showCollapseButton: false,
  submitOnEnter: true,
  schema: [
    {
      component: 'Input',
      fieldName: 'name',
      label: $t('page.tst.type.name'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'Input',
      fieldName: 'code',
      label: $t('page.tst.type.code'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'Select',
      fieldName: 'isEnabled',
      label: $t('ui.table.status'),
      componentProps: {
        options: [
          { value: 'true', label: $t('enum.enable.true') },
          { value: 'false', label: $t('enum.enable.false') },
        ],
        placeholder: $t('ui.placeholder.select'),
        allowClear: true,
        showSearch: true,
      },
    },
  ],
};

// 表格
const gridOptions: VxeGridProps<TestType> = {
  height: 'auto',
  stripe: false,
  toolbarConfig: { custom: true, export: true, refresh: true, zoom: true },
  exportConfig: {},
  pagerConfig: {},
  rowConfig: { isHover: true, keyField: 'id' },
  proxyConfig: {
    ajax: {
      // 列表数据加载（name__icontains 由 PaginationQuery 处理，code 精确/模糊按后端）
      query: async ({ page }, formValues) => {
        return await fetchListTestTypes(
          new PaginationQuery({
            paging: { page: page.currentPage, pageSize: page.pageSize },
            formValues,
          }),
        );
      },
    },
  },
  columns: [
    { title: $t('ui.table.seq'), type: 'seq', width: 50 },
    { title: $t('page.tst.type.name'), field: 'name', minWidth: 140 },
    { title: $t('page.tst.type.code'), field: 'code', minWidth: 140 },
    { title: $t('page.tst.type.itemCount'), field: 'itemCount', width: 90 },
    {
      title: $t('page.tst.type.description'),
      field: 'description',
      minWidth: 160,
      showOverflow: 'tooltip',
    },
    {
      title: $t('ui.table.status'),
      field: 'isEnabled',
      slots: { default: 'isEnabled' },
      width: 90,
    },
    {
      title: '预置',
      field: 'isPreset',
      slots: { default: 'isPreset' },
      width: 80,
    },
    {
      title: $t('ui.table.createdAt'),
      field: 'createdAt',
      formatter: 'formatDateTime',
      width: 160,
    },
    {
      title: $t('ui.table.action'),
      field: 'action',
      fixed: 'right',
      slots: { default: 'action' },
      width: 100,
    },
  ],
};

const [Grid, gridApi] = useVbenVxeGrid({ gridOptions, formOptions });

// 新建/编辑抽屉
const [Drawer, drawerApi] = useVbenDrawer({
  connectedComponent: TestTypeDrawer,
  onOpenChange(isOpen: boolean) {
    // 关闭时重载
    if (!isOpen) {
      gridApi.reload();
    }
  },
});

// 打开抽屉
function openDrawer(create: boolean, row?: any) {
  drawerApi.setData({ create, row });
  drawerApi.open();
}

// 新建
function handleCreate() {
  openDrawer(true);
}

// 编辑
function handleEdit(row: any) {
  openDrawer(false, row);
}

// 删除（批量语义，单条传 [row.id]；预置/被引用后端 409，文案直出）
async function handleDelete(row: any) {
  try {
    await deleteTestTypes({ ids: [row.id] });
    notification.success({ message: $t('ui.notification.delete_success') });
    await gridApi.reload();
  } catch (error) {
    notification.error({
      message: bizErrMsg(error, $t('ui.notification.delete_failed')),
    });
  }
}
</script>

<template>
  <Page auto-content-height>
    <Grid :table-title="$t('menu.tst.testType')">
      <template #toolbar-tools>
        <a-button class="mr-2" type="primary" @click="handleCreate">
          {{ $t('page.tst.type.button.create') }}
        </a-button>
      </template>
      <!-- 启用状态 -->
      <template #isEnabled="{ row }">
        <a-tag :color="enableBoolToColor(row.isEnabled)">
          {{ enableBoolToName(row.isEnabled) }}
        </a-tag>
      </template>
      <!-- 预置标记 -->
      <template #isPreset="{ row }">
        <a-tag v-if="row.isPreset" color="#FA8C16">预置</a-tag>
        <span v-else>-</span>
      </template>
      <!-- 操作列 -->
      <template #action="{ row }">
        <a-space :size="0">
          <a-button
            type="link"
            :icon="h(LucideFilePenLine)"
            @click.stop="handleEdit(row)"
          />
          <a-popconfirm
            :cancel-text="$t('ui.button.cancel')"
            :ok-text="$t('ui.button.ok')"
            :title="
              $t('ui.text.do_you_want_delete', {
                moduleName: $t('page.tst.type.moduleName'),
              })
            "
            @confirm="handleDelete(row)"
          >
            <a-button danger type="link" :icon="h(LucideTrash2)" />
          </a-popconfirm>
        </a-space>
      </template>
    </Grid>
    <Drawer />
  </Page>
</template>
