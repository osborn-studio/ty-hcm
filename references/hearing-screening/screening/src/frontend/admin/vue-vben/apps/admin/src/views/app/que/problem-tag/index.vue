<script lang="ts" setup>
import type { VxeGridProps } from '#/adapter/vxe-table';

import { h } from 'vue';

import { Page, useVbenDrawer, type VbenFormProps } from '@vben/common-ui';
import {
  LucideEllipsisVertical,
  LucideFilePenLine,
  LucideTrash2,
} from '@vben/icons';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  enableBoolToColor,
  enableBoolToName,
  fetchListProblemTags,
  PaginationQuery,
  type questionnaireservicev1_ProblemTag as ProblemTag,
  useDeleteProblemTag,
} from '#/api';
import { $t } from '#/locales';

import ProblemTagDrawer from './problem-tag-drawer.vue';
import ProblemsDrawer from './problems-drawer.vue';

const { mutateAsync: deleteProblemTag } = useDeleteProblemTag();

const formOptions: VbenFormProps = {
  // 默认展开
  collapsed: false,
  // 控制表单是否显示折叠按钮
  showCollapseButton: false,
  // 按下回车时是否提交表单
  submitOnEnter: true,
  schema: [
    {
      component: 'Input',
      fieldName: 'name',
      label: $t('page.que.problemTag.name'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'Input',
      fieldName: 'code',
      label: $t('page.que.problemTag.code'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'Select',
      fieldName: 'isEnabled',
      label: $t('page.que.problemTag.isEnabled'),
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

const gridOptions: VxeGridProps<ProblemTag> = {
  height: 'auto',
  stripe: false,
  toolbarConfig: {
    custom: true,
    export: true,
    import: false,
    refresh: true,
    zoom: true,
  },
  exportConfig: {},
  pagerConfig: {},
  rowConfig: {
    isHover: true,
    keyField: 'id',
  },
  proxyConfig: {
    ajax: {
      query: async ({ page }, formValues) => {
        return await fetchListProblemTags(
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
    { title: $t('page.que.problemTag.name'), field: 'name', minWidth: 140 },
    { title: $t('page.que.problemTag.code'), field: 'code', minWidth: 140 },
    {
      title: $t('page.que.problemTag.isEnabled'),
      field: 'isEnabled',
      slots: { default: 'isEnabled' },
      width: 100,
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
      width: 130,
    },
  ],
};

const [Grid, gridApi] = useVbenVxeGrid({ gridOptions, formOptions });

// 新建/编辑标签抽屉
const [Drawer, drawerApi] = useVbenDrawer({
  connectedComponent: ProblemTagDrawer,

  onOpenChange(isOpen: boolean) {
    if (!isOpen) {
      // 关闭时重载表格数据
      gridApi.reload();
    }
  },
});

// 查看问题（按标签反查）抽屉
const [ViewProblemsDrawer, viewProblemsDrawerApi] = useVbenDrawer({
  connectedComponent: ProblemsDrawer,
});

function openDrawer(create: boolean, row?: any) {
  drawerApi.setData({
    create,
    row,
  });
  drawerApi.open();
}

/* 创建 */
function handleCreate() {
  openDrawer(true);
}

/* 编辑 */
function handleEdit(row: any) {
  openDrawer(false, row);
}

/* 查看问题（按标签反查） */
function handleViewProblems(row: any) {
  viewProblemsDrawerApi.setData({ row });
  viewProblemsDrawerApi.open();
}

/* 删除（ProblemTag 删除为批量语义 ids[]，单条删除传 [row.id]） */
async function handleDelete(row: any) {
  try {
    await deleteProblemTag({ ids: [row.id] });

    notification.success({
      message: $t('ui.notification.delete_success'),
    });

    await gridApi.reload();
  } catch {
    notification.error({
      message: $t('ui.notification.delete_failed'),
    });
  }
}
</script>

<template>
  <Page auto-content-height>
    <Grid :table-title="$t('menu.que.problemTag')">
      <template #toolbar-tools>
        <a-button class="mr-2" type="primary" @click="handleCreate">
          {{ $t('page.que.problemTag.button.create') }}
        </a-button>
      </template>
      <template #isEnabled="{ row }">
        <a-tag :color="enableBoolToColor(row.isEnabled)">
          {{ enableBoolToName(row.isEnabled) }}
        </a-tag>
      </template>
      <template #action="{ row }">
        <a-space :size="0">
          <!-- 编辑 -->
          <a-tooltip :title="$t('page.que.problemTag.button.edit')">
            <a-button
              type="link"
              :icon="h(LucideFilePenLine)"
              @click.stop="handleEdit(row)"
            />
          </a-tooltip>
          <!-- 更多：查看问题（按标签反查） -->
          <a-tooltip :title="$t('page.que.problemTag.button.more')">
            <a-dropdown>
              <a-button
                type="link"
                :icon="h(LucideEllipsisVertical)"
                @click.stop
              />
              <template #overlay>
                <a-menu>
                  <a-menu-item @click="handleViewProblems(row)">
                    {{ $t('page.que.problemTag.button.viewProblems') }}
                  </a-menu-item>
                </a-menu>
              </template>
            </a-dropdown>
          </a-tooltip>
          <!-- 删除 -->
          <a-tooltip :title="$t('page.que.problemTag.button.delete')">
            <a-popconfirm
              :cancel-text="$t('ui.button.cancel')"
              :ok-text="$t('ui.button.ok')"
              :title="
                $t('ui.text.do_you_want_delete', {
                  moduleName: $t('page.que.problemTag.moduleName'),
                })
              "
              @confirm="handleDelete(row)"
            >
              <a-button danger type="link" :icon="h(LucideTrash2)" />
            </a-popconfirm>
          </a-tooltip>
        </a-space>
      </template>
    </Grid>
    <Drawer />
    <ViewProblemsDrawer />
  </Page>
</template>
