<script lang="ts" setup>
import type { VxeGridProps } from '#/adapter/vxe-table';

import { h } from 'vue';

import { Page, useVbenDrawer, type VbenFormProps } from '@vben/common-ui';
import { LucideFilePenLine, LucideLink, LucideTrash2 } from '@vben/icons';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  dataTypeList,
  dataTypeToName,
  enableBoolToColor,
  enableBoolToName,
  entryModeList,
  entryModeToName,
  fetchListTestItems,
  fetchListTestTypes,
  PaginationQuery,
  sideList,
  sideToName,
  type hearingtestservicev1_TestItem as TestItem,
  useDeleteTestItems,
} from '#/api';
import { $t } from '#/locales';

import { bizErrMsg } from '../utils';
import MappingDrawer from './mapping-drawer.vue';
import TestItemDrawer from './test-item-drawer.vue';

const { mutateAsync: deleteTestItems } = useDeleteTestItems();

// 搜索表单
const formOptions: VbenFormProps = {
  collapsed: false,
  showCollapseButton: false,
  submitOnEnter: true,
  schema: [
    {
      component: 'Input',
      fieldName: 'name',
      label: $t('page.tst.item.name'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'ApiSelect',
      fieldName: 'test_type_id',
      label: $t('page.tst.item.testType'),
      componentProps: {
        allowClear: true,
        showSearch: true,
        placeholder: $t('ui.placeholder.select'),
        api: async () => {
          const result = await fetchListTestTypes(new PaginationQuery({}));
          return result.items;
        },
        afterFetch: (list: any[]) =>
          list.map((i) => ({ label: i.name, value: i.id })),
        filterOption: (input: string, option: any) =>
          option.label.toLowerCase().includes(input.toLowerCase()),
      },
    },
    {
      component: 'Select',
      fieldName: 'data_type',
      label: $t('page.tst.item.dataType'),
      componentProps: {
        options: dataTypeList,
        placeholder: $t('ui.placeholder.select'),
        allowClear: true,
      },
    },
    {
      component: 'Select',
      fieldName: 'side',
      label: $t('page.tst.item.side'),
      componentProps: {
        options: sideList,
        placeholder: $t('ui.placeholder.select'),
        allowClear: true,
      },
    },
    {
      component: 'Select',
      fieldName: 'entry_mode',
      label: $t('page.tst.item.entryMode'),
      componentProps: {
        options: entryModeList,
        placeholder: $t('ui.placeholder.select'),
        allowClear: true,
      },
    },
  ],
};

// 表格
const gridOptions: VxeGridProps<TestItem> = {
  height: 'auto',
  toolbarConfig: { custom: true, export: true, refresh: true, zoom: true },
  exportConfig: {},
  pagerConfig: {},
  rowConfig: { isHover: true, keyField: 'id' },
  proxyConfig: {
    ajax: {
      query: async ({ page }, formValues) => {
        return await fetchListTestItems(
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
    { title: $t('page.tst.item.name'), field: 'name', minWidth: 150 },
    { title: $t('page.tst.item.code'), field: 'code', minWidth: 140 },
    {
      title: $t('page.tst.item.dataType'),
      field: 'dataType',
      slots: { default: 'dataType' },
      width: 90,
    },
    {
      title: $t('page.tst.item.side'),
      field: 'side',
      slots: { default: 'side' },
      width: 80,
    },
    {
      title: $t('page.tst.item.entryMode'),
      field: 'entryMode',
      slots: { default: 'entryMode' },
      width: 110,
    },
    { title: $t('page.tst.item.unit'), field: 'unit', width: 90 },
    {
      title: $t('page.tst.item.refComboCount'),
      field: 'refComboCount',
      width: 90,
    },
    {
      title: $t('ui.table.status'),
      field: 'isEnabled',
      slots: { default: 'isEnabled' },
      width: 80,
    },
    {
      title: '预置',
      field: 'isPreset',
      slots: { default: 'isPreset' },
      width: 70,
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

const [Drawer, drawerApi] = useVbenDrawer({
  connectedComponent: TestItemDrawer,
  onOpenChange(isOpen: boolean) {
    if (!isOpen) {
      gridApi.reload();
    }
  },
});

// 映射配置抽屉（TST-03）
const [MappingDrawerComp, mappingDrawerApi] = useVbenDrawer({
  connectedComponent: MappingDrawer,
  onOpenChange(isOpen: boolean) {
    if (!isOpen) {
      gridApi.reload();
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
// 打开映射配置（仅 DEVICE 条目）
function handleMapping(row: any) {
  mappingDrawerApi.setData({ row });
  mappingDrawerApi.open();
}
async function handleDelete(row: any) {
  try {
    await deleteTestItems({ ids: [row.id] });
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
    <Grid :table-title="$t('menu.tst.testItem')">
      <template #toolbar-tools>
        <a-button class="mr-2" type="primary" @click="handleCreate">
          {{ $t('page.tst.item.button.create') }}
        </a-button>
      </template>
      <template #dataType="{ row }">
        <a-tag>{{ dataTypeToName(row.dataType) }}</a-tag>
      </template>
      <template #side="{ row }">
        {{ sideToName(row.side) }}
      </template>
      <template #entryMode="{ row }">
        {{ entryModeToName(row.entryMode) }}
      </template>
      <template #isEnabled="{ row }">
        <a-tag :color="enableBoolToColor(row.isEnabled)">
          {{ enableBoolToName(row.isEnabled) }}
        </a-tag>
      </template>
      <template #isPreset="{ row }">
        <a-tag v-if="row.isPreset" color="#FA8C16">预置</a-tag>
        <span v-else>-</span>
      </template>
      <template #action="{ row }">
        <a-space :size="0">
          <a-button
            type="link"
            :icon="h(LucideFilePenLine)"
            @click.stop="handleEdit(row)"
          />
          <!-- 配置映射：仅设备回填条目 -->
          <a-button
            v-if="row.entryMode === 'DEVICE'"
            type="link"
            :icon="h(LucideLink)"
            @click.stop="handleMapping(row)"
          />
          <a-popconfirm
            :cancel-text="$t('ui.button.cancel')"
            :ok-text="$t('ui.button.ok')"
            :title="
              $t('ui.text.do_you_want_delete', {
                moduleName: $t('page.tst.item.moduleName'),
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
    <MappingDrawerComp />
  </Page>
</template>
