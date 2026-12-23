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
  enableList,
  fetchListProblems,
  PaginationQuery,
  questionTypeList,
  questionTypeToColor,
  questionTypeToName,
  useDeleteProblem,
} from '#/api';
import { type questionnaireservicev1_Problem as Problem } from '#/api';
import { $t } from '#/locales';

import ProblemDrawer from './problem-drawer.vue';

// 批量删除 hook（入参 { ids }，后端整批原子）
const { mutateAsync: deleteProblem } = useDeleteProblem();

// 搜索表单（过滤键为后端 ent 字段 snake_case）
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
      fieldName: 'title__icontains',
      label: $t('page.que.problem.title'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'Select',
      fieldName: 'question_type',
      label: $t('page.que.problem.questionType'),
      componentProps: {
        options: questionTypeList,
        placeholder: $t('ui.placeholder.select'),
        filterOption: (input: string, option: any) =>
          option.label.toLowerCase().includes(input.toLowerCase()),
        allowClear: true,
        showSearch: true,
      },
    },
    {
      component: 'Select',
      fieldName: 'is_enabled',
      label: $t('page.que.problem.isEnabled'),
      componentProps: {
        options: enableList,
        placeholder: $t('ui.placeholder.select'),
        allowClear: true,
      },
    },
  ],
};

const gridOptions: VxeGridProps<Problem> = {
  height: 'auto',
  stripe: false,
  toolbarConfig: {
    custom: true,
    export: false,
    import: false,
    refresh: true,
    zoom: true,
  },
  exportConfig: {},
  pagerConfig: {},
  // 显式 keyField 保证勾选行唯一标识（C5-2）
  rowConfig: {
    isHover: true,
    keyField: 'id',
  },

  proxyConfig: {
    ajax: {
      query: async ({ page }, formValues) => {
        // orderBy:['id'] 保证确定性分页（防并发插入跳页）
        return await fetchListProblems(
          new PaginationQuery({
            paging: { page: page.currentPage, pageSize: page.pageSize },
            orderBy: ['id'],
            formValues,
          }),
        );
      },
    },
  },

  columns: [
    // 勾选列（批量删除）
    { type: 'checkbox', width: 50 },
    { title: $t('ui.table.seq'), type: 'seq', width: 50 },
    { title: $t('page.que.problem.title'), field: 'title', minWidth: 200 },
    {
      title: $t('page.que.problem.questionType'),
      field: 'questionType',
      slots: { default: 'questionType' },
      width: 110,
    },
    {
      title: $t('page.que.problem.optionsCount'),
      field: 'options',
      slots: { default: 'optionsCount' },
      width: 90,
    },
    {
      title: $t('page.que.problem.isEnabled'),
      field: 'isEnabled',
      slots: { default: 'isEnabled' },
      width: 90,
    },
    {
      title: $t('ui.table.createdAt'),
      field: 'createdAt',
      formatter: 'formatDateTime',
      width: 140,
    },
    {
      title: $t('ui.table.action'),
      field: 'action',
      fixed: 'right',
      slots: { default: 'action' },
      width: 90,
    },
  ],
};

const [Grid, gridApi] = useVbenVxeGrid({ gridOptions, formOptions });

const [Drawer, drawerApi] = useVbenDrawer({
  // 连接抽离的组件
  connectedComponent: ProblemDrawer,

  onOpenChange(isOpen: boolean) {
    if (!isOpen) {
      // 关闭时，重载表格数据（写后刷新父列表）
      gridApi.reload();
    }
  },
});

function openDrawer(create: boolean, row?: Problem) {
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
function handleEdit(row: Problem) {
  openDrawer(false, row);
}

/* 批量删除（勾选行；后端整批原子，任一被引用则整批拒绝） */
async function handleBatchDelete() {
  const records = (gridApi.grid?.getCheckboxRecords() ?? []) as Problem[];
  const ids = records
    .map((r) => r.id)
    .filter((v) => v !== null && v !== undefined);
  if (ids.length === 0) {
    notification.warning({
      message: $t('page.que.problem.tip.selectFirst'),
    });
    return;
  }
  try {
    await deleteProblem({ ids });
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

/* 单行删除（同样走批量接口，传单元素 id 数组） */
async function handleDelete(row: Problem) {
  try {
    await deleteProblem({ ids: [row.id!] });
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
    <Grid :table-title="$t('menu.que.problemBank')">
      <template #toolbar-tools>
        <a-button class="mr-2" type="primary" @click="handleCreate">
          {{ $t('page.que.problem.button.create') }}
        </a-button>
        <a-popconfirm
          :cancel-text="$t('ui.button.cancel')"
          :ok-text="$t('ui.button.ok')"
          :title="
            $t('ui.text.do_you_want_delete', {
              moduleName: $t('page.que.problem.moduleName'),
            })
          "
          @confirm="handleBatchDelete"
        >
          <a-button class="mr-2" danger type="primary">
            {{ $t('page.que.problem.button.batchDelete') }}
          </a-button>
        </a-popconfirm>
      </template>
      <template #questionType="{ row }">
        <a-tag :color="questionTypeToColor(row.questionType)">
          {{ questionTypeToName(row.questionType) }}
        </a-tag>
      </template>
      <template #optionsCount="{ row }">
        {{ row.options?.length ?? 0 }}
      </template>
      <template #isEnabled="{ row }">
        <a-tag :color="enableBoolToColor(row.isEnabled)">
          {{ enableBoolToName(row.isEnabled) }}
        </a-tag>
      </template>
      <template #action="{ row }">
        <!-- 编辑 -->
        <a-tooltip :title="$t('page.que.problem.button.edit')">
          <a-button
            type="link"
            :icon="h(LucideFilePenLine)"
            @click.stop="handleEdit(row)"
          />
        </a-tooltip>
        <!-- 删除 -->
        <a-tooltip :title="$t('page.que.problem.button.delete')">
          <a-popconfirm
            :cancel-text="$t('ui.button.cancel')"
            :ok-text="$t('ui.button.ok')"
            :title="
              $t('ui.text.do_you_want_delete', {
                moduleName: $t('page.que.problem.moduleName'),
              })
            "
            @confirm="handleDelete(row)"
          >
            <a-button danger type="link" :icon="h(LucideTrash2)" />
          </a-popconfirm>
        </a-tooltip>
      </template>
    </Grid>
    <Drawer />
  </Page>
</template>
