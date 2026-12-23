<script lang="ts" setup>
import type { VbenFormProps } from '@vben/common-ui';

import type { VxeGridProps } from '#/adapter/vxe-table';

import { Page } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchListActivities,
  fetchListStores,
  fetchListVerifications,
  forceVerifyToColor,
  PaginationQuery,
} from '#/api';

// 搜索表单：活动/预约门店
const formOptions: VbenFormProps = {
  collapsed: false,
  showCollapseButton: false,
  submitOnEnter: true,
  schema: [
    {
      component: 'ApiSelect',
      fieldName: 'activityId',
      label: $t('menu.activity.moduleName'),
      componentProps: {
        showSearch: true,
        allowClear: true,
        placeholder: $t('ui.placeholder.select'),
        filterOption: (input: string, option: any) =>
          option.label.toLowerCase().includes(input.toLowerCase()),
        afterFetch: (data: any[]) =>
          data.map((item: any) => ({ label: item.name, value: item.id })),
        api: async () => {
          const result = await fetchListActivities(
            new PaginationQuery({ formValues: { status: 'PUBLISHED,IN_PROGRESS,ENDED' } }),
          );
          return result.items;
        },
      },
    },
    {
      component: 'ApiSelect',
      fieldName: 'storeId',
      label: $t('page.verification.appointedStore'),
      componentProps: {
        showSearch: true,
        allowClear: true,
        placeholder: $t('ui.placeholder.select'),
        filterOption: (input: string, option: any) =>
          option.label.toLowerCase().includes(input.toLowerCase()),
        afterFetch: (data: any[]) =>
          data.map((item: any) => ({ label: item.name, value: item.id })),
        api: async () => {
          const result = await fetchListStores(
            new PaginationQuery({ formValues: { status: 'ENABLED' } }),
          );
          return result.items;
        },
      },
    },
  ],
};

// 核销记录表格（append-only 只读）
const gridOptions: VxeGridProps = {
  toolbarConfig: { custom: true, export: true, refresh: true, zoom: true },
  exportConfig: {},
  pagerConfig: {},
  rowConfig: { isHover: true },
  height: 'auto',
  stripe: true,
  proxyConfig: {
    ajax: {
      query: async ({ page }, formValues) => {
        return await fetchListVerifications(
          new PaginationQuery({
            paging: { page: page.currentPage, pageSize: page.pageSize },
            formValues,
          }),
        );
      },
    },
  },
  columns: [
    {
      title: $t('page.verification.subjectNo'),
      field: 'subjectNo',
    },
    {
      title: $t('page.verification.verifyCode'),
      field: 'verifyCode',
    },
    {
      title: $t('page.verification.appointedStore'),
      field: 'appointedStoreName',
    },
    {
      title: $t('page.verification.actualStore'),
      field: 'actualVerifyStoreName',
    },
    {
      title: $t('page.verification.forceVerify'),
      field: 'forceVerify',
      slots: { default: 'forceVerify' },
    },
    {
      title: $t('page.verification.operatedBy'),
      field: 'operatedByName',
    },
    {
      title: $t('page.verification.operatedAt'),
      field: 'operatedAt',
      formatter: 'formatDateTime',
    },
  ],
};

const [Grid] = useVbenVxeGrid({ gridOptions, formOptions });
</script>

<template>
  <Page auto-content-height>
    <Grid :table-title="$t('menu.verification.records')">
      <template #forceVerify="{ row }">
        <a-tag :color="forceVerifyToColor(row.forceVerify)">
          {{ row.forceVerify ? $t('enum.boolYesNo.true') : $t('enum.boolYesNo.false') }}
        </a-tag>
      </template>
    </Grid>
  </Page>
</template>
