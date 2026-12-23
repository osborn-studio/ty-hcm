<script lang="ts" setup>
import type { VbenFormProps } from '@vben/common-ui';

import type { VxeGridProps } from '#/adapter/vxe-table';

import { Page, useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  appointmentSlotToName,
  fetchListActivities,
  fetchListPendingVerifications,
  fetchListStores,
  PaginationQuery,
  verifyCodeStatusToColor,
  verifyCodeStatusToName,
} from '#/api';

import VerifyDrawer from './verify-drawer.vue';

// 搜索表单：活动场次（必填，核销名单按场次组织）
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
          // 查询所有未关闭的活动（排除 CLOSED）
          const result = await fetchListActivities(
            new PaginationQuery({ formValues: { status: 'PUBLISHED,IN_PROGRESS,ENDED' } }),
          );
          return result.items;
        },
      },
    },
    // F-3：门店过滤（主办方有效；店员由服务端绑定门店收敛，此字段忽略）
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
    // F-3：关键字（受试者编号/手机号）
    {
      component: 'Input',
      fieldName: 'keyword',
      label: $t('page.verification.subjectNo'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    // F-3：预约时间区间
    {
      component: 'RangePicker',
      fieldName: 'appointmentTime',
      label: $t('page.verification.appointmentTime'),
      componentProps: {
        allowClear: true,
        showTime: false,
      },
    },
  ],
};

// 待核销名单表格
const gridOptions: VxeGridProps = {
  toolbarConfig: { custom: true, refresh: true, zoom: true },
  pagerConfig: { enabled: false }, // 单门店数据量可控，本期全量返回
  rowConfig: { isHover: true },
  height: 'auto',
  stripe: true,
  proxyConfig: {
    ajax: {
      query: async (_page, formValues) => {
        // F-3：RangePicker [start,end] → appointmentTimeFrom/To（RFC3339，后端 B-4 后过滤）
        const fv: Record<string, any> = { ...formValues };
        if (
          Array.isArray(fv.appointmentTime) &&
          fv.appointmentTime.length === 2
        ) {
          const [start, end] = fv.appointmentTime as any[];
          fv.appointmentTimeFrom =
            start?.format?.('YYYY-MM-DDTHH:mm:ssZ') ?? '';
          fv.appointmentTimeTo = end?.format?.('YYYY-MM-DDTHH:mm:ssZ') ?? '';
          delete fv.appointmentTime;
        }
        // 添加时间戳强制每次查询都重新请求（_t 字段会被 PaginationQuery 过滤，不会发送到后端）
        fv._t = Date.now();
        return await fetchListPendingVerifications(
          new PaginationQuery({ formValues: fv }),
        );
      },
    },
  },
  columns: [
    { title: $t('page.verification.subjectNo'), field: 'subjectNo' },
    { title: $t('page.verification.phone'), field: 'phone', width: 130 },
    {
      title: $t('menu.activity.moduleName'),
      field: 'activityName',
      width: 160,
    },
    {
      title: $t('page.verification.appointedStore'),
      field: 'appointedStoreName',
    },
    {
      title: $t('page.verification.appointmentTime'),
      field: 'appointmentTime',
      formatter: 'formatDateTime',
      width: 150,
    },
    { title: $t('page.verification.appointmentSlot'), field: 'appointmentSlot', width: 90, slots: { default: 'appointmentSlot' } },
    {
      title: $t('page.verification.verifyCodeStatus'),
      field: 'verifyCodeStatus',
      slots: { default: 'verifyCodeStatus' },
      width: 110,
    },
  ],
};

const [Grid, gridApi] = useVbenVxeGrid({ gridOptions, formOptions });

// 核销弹窗（核销成功关闭后刷新名单）
const [Drawer, drawerApi] = useVbenDrawer({
  connectedComponent: VerifyDrawer,
  onOpenChange(isOpen: boolean) {
    if (!isOpen) {
      gridApi.reload();
    }
  },
});

function openVerify() {
  drawerApi.setData({});
  drawerApi.open();
}
</script>

<template>
  <Page auto-content-height>
    <Grid :table-title="$t('menu.verification.pending')">
      <template #toolbar-tools>
        <a-button class="mr-2" type="primary" @click="openVerify">
          {{ $t('menu.verification.moduleName') }}
        </a-button>
      </template>
      <template #verifyCodeStatus="{ row }">
        <a-tag :color="verifyCodeStatusToColor(row.verifyCodeStatus)">
          {{ verifyCodeStatusToName(row.verifyCodeStatus) }}
        </a-tag>
      </template>
      <template #appointmentSlot="{ row }">
        {{ appointmentSlotToName(row.appointmentSlot) }}
      </template>
    </Grid>
    <Drawer />
  </Page>
</template>
