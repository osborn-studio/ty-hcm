<script lang="ts" setup>
import type { VbenFormProps } from '@vben/common-ui';

import type { VxeGridProps } from '#/adapter/vxe-table';

import { Page } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  couponStatusList,
  couponStatusToColor,
  couponStatusToName,
  fetchListActivities,
  fetchListCouponIssues,
  PaginationQuery,
} from '#/api';

// 搜索表单：活动 / 受试者编号 / 核销状态（CV-R21）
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
            new PaginationQuery({
              formValues: { status: 'PUBLISHED,IN_PROGRESS,ENDED' },
            }),
          );
          return result.items;
        },
      },
    },
    {
      component: 'Input',
      fieldName: 'keyword',
      label: $t('page.verification.subjectNo'),
      componentProps: { placeholder: '受试者编号', allowClear: true },
    },
    {
      component: 'Select',
      fieldName: 'status',
      label: $t('page.verification.status'),
      componentProps: {
        options: couponStatusList,
        allowClear: true,
        showSearch: true,
        placeholder: $t('ui.placeholder.select'),
        filterOption: (input: string, option: any) =>
          option.label.toLowerCase().includes(input.toLowerCase()),
      },
    },
  ],
};

// 优惠券发放记录表格（CV-03；只读，不下发券码明文 CV-R23；JOIN 字段 subjectNo/activityName/issuedByName）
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
        return await fetchListCouponIssues(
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
      minWidth: 130,
    },
    {
      title: $t('menu.activity.moduleName'),
      field: 'activityName',
      minWidth: 140,
    },
    {
      title: $t('page.verification.couponName'),
      field: 'couponName',
      minWidth: 120,
    },
    {
      title: $t('page.verification.benefitDesc'),
      field: 'benefitDesc',
      minWidth: 160,
      showOverflow: 'tooltip',
    },
    {
      title: $t('page.verification.validFrom'),
      field: 'validFrom',
      formatter: 'formatDateTime',
      width: 140,
    },
    {
      title: $t('page.verification.validUntil'),
      field: 'validUntil',
      formatter: 'formatDateTime',
      width: 140,
    },
    {
      title: $t('page.verification.status'),
      field: 'status',
      slots: { default: 'status' },
      width: 95,
    },
    {
      title: $t('page.verification.issuedAt'),
      field: 'issuedAt',
      formatter: 'formatDateTime',
      width: 140,
    },
    {
      title: $t('page.verification.usedAt'),
      field: 'usedAt',
      formatter: 'formatDateTime',
      width: 140,
    },
    {
      title: $t('page.verification.issuedByName'),
      field: 'issuedByName',
      width: 100,
    },
  ],
};

const [Grid] = useVbenVxeGrid({ gridOptions, formOptions });
</script>

<template>
  <Page auto-content-height>
    <Grid :table-title="$t('menu.verification.couponIssues')">
      <template #status="{ row }">
        <a-tag :color="couponStatusToColor(row.status)">
          {{ couponStatusToName(row.status) }}
        </a-tag>
      </template>
    </Grid>
  </Page>
</template>
