<script lang="ts" setup>
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { hearingtestservicev1_TestCombo as TestCombo } from '#/api';

import { h, reactive } from 'vue';

import { Page, useVbenDrawer, type VbenFormProps } from '@vben/common-ui';
import {
  LucideEllipsisVertical,
  LucideFilePenLine,
  LucideLink,
  LucideTrash2,
} from '@vben/icons';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  comboSourceTypeToName,
  comboStatusList,
  comboStatusToColor,
  comboStatusToName,
  enableBoolToColor,
  enableBoolToName,
  fetchListTestCombos,
  PaginationQuery,
  useCopyCombo,
  useCreateComboFromTemplate,
  useDeleteTestCombos,
  usePublishCombo,
  useSaveComboAsTemplate,
  useUnpublishCombo,
} from '#/api';
import { $t } from '#/locales';
import { router } from '#/router';

import { bizErrMsg } from '../utils';
import TestComboDrawer from './test-combo-drawer.vue';
import UsageDrawer from './usage-drawer.vue';

const { mutateAsync: deleteCombos } = useDeleteTestCombos();
const { mutateAsync: publishCombo } = usePublishCombo();
const { mutateAsync: unpublishCombo } = useUnpublishCombo();
const { mutateAsync: saveAsTemplate } = useSaveComboAsTemplate();
const { mutateAsync: fromTemplate } = useCreateComboFromTemplate();
const { mutateAsync: copyCombo } = useCopyCombo();

// 复制 / 转模板 / 从模板创建 模态框状态
const copyModal = reactive({ open: false, row: {} as any, name: '' });
const templateModal = reactive({ open: false, row: {} as any, name: '' });
const fromTemplateModal = reactive({
  open: false,
  templateId: undefined as number | undefined,
  name: '',
  templates: [] as { label: string; value: number }[],
});

// LOCKED 终态或预置：禁编辑/编排/删除
function locked(row: TestCombo) {
  return row.status === 'LOCKED' || row.isPreset === true;
}
// 发布：DRAFT 且非模板
function canPublish(row: TestCombo) {
  return row.status === 'DRAFT' && row.isTemplate !== true;
}
// 撤回：仅 PUBLISHED
function canUnpublish(row: TestCombo) {
  return row.status === 'PUBLISHED';
}

const formOptions: VbenFormProps = {
  collapsed: false,
  showCollapseButton: false,
  submitOnEnter: true,
  schema: [
    {
      component: 'Input',
      fieldName: 'name',
      label: $t('page.tst.combo.name'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'Select',
      fieldName: 'is_template',
      label: $t('page.tst.combo.isTemplate'),
      componentProps: {
        options: [
          { value: 'true', label: $t('enum.enable.true') },
          { value: 'false', label: $t('enum.enable.false') },
        ],
        placeholder: $t('ui.placeholder.select'),
        allowClear: true,
      },
    },
    {
      component: 'Select',
      fieldName: 'status',
      label: $t('page.tst.combo.status'),
      componentProps: {
        options: comboStatusList,
        placeholder: $t('ui.placeholder.select'),
        allowClear: true,
      },
    },
  ],
};

const gridOptions: VxeGridProps<TestCombo> = {
  height: 'auto',
  toolbarConfig: { custom: true, export: true, refresh: true, zoom: true },
  exportConfig: {},
  pagerConfig: {},
  rowConfig: { isHover: true, keyField: 'id' },
  proxyConfig: {
    ajax: {
      query: async ({ page }, formValues) => {
        return await fetchListTestCombos(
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
    { title: $t('page.tst.combo.name'), field: 'name', minWidth: 180 },
    {
      title: $t('page.tst.combo.lifecycle'),
      field: 'status',
      slots: { default: 'status' },
      width: 100,
    },
    {
      title: $t('page.tst.combo.isTemplate'),
      field: 'isTemplate',
      slots: { default: 'isTemplate' },
      width: 90,
    },
    {
      title: $t('page.tst.combo.sourceType'),
      field: 'sourceType',
      slots: { default: 'sourceType' },
      width: 90,
    },
    {
      title: $t('page.tst.combo.structVersion'),
      field: 'structVersion',
      width: 90,
    },
    {
      title: '预置',
      field: 'isPreset',
      slots: { default: 'isPreset' },
      width: 70,
    },
    {
      title: $t('ui.table.createdAt'),
      field: 'createdAt',
      formatter: 'formatDateTime',
      width: 160,
    },
    {
      title: $t('page.tst.combo.enableStatus'),
      field: 'isEnabled',
      slots: { default: 'isEnabled' },
      width: 90,
    },
    {
      title: $t('ui.table.action'),
      field: 'action',
      fixed: 'right',
      slots: { default: 'action' },
      width: 220,
    },
  ],
};

const [Grid, gridApi] = useVbenVxeGrid({ gridOptions, formOptions });

const [Drawer, drawerApi] = useVbenDrawer({
  connectedComponent: TestComboDrawer,
  onOpenChange(isOpen: boolean) {
    if (!isOpen) {
      gridApi.reload();
    }
  },
});

// 新建
function handleCreate() {
  drawerApi.setData({ create: true });
  drawerApi.open();
}
// 编辑元信息（LOCKED/预置已隐藏按钮）
function handleEdit(row: TestCombo) {
  drawerApi.setData({ create: false, row });
  drawerApi.open();
}
// 编排条目 → 编辑器路由
function handleEditItems(row: TestCombo) {
  router.push(`/tst/test-combo/${row.id}/editor`);
}
// 发布
async function handlePublish(row: TestCombo) {
  try {
    await publishCombo({ id: row.id! });
    notification.success({ message: $t('ui.notification.update_success') });
    await gridApi.reload();
  } catch (error) {
    notification.error({
      message: bizErrMsg(error, $t('page.tst.combo.button.publish')),
    });
  }
}
// 撤回
async function handleUnpublish(row: TestCombo) {
  try {
    await unpublishCombo({ id: row.id! });
    notification.success({ message: $t('ui.notification.update_success') });
    await gridApi.reload();
  } catch (error) {
    notification.error({
      message: bizErrMsg(error, $t('page.tst.combo.button.unpublish')),
    });
  }
}
// 删除（LOCKED/预置/被引用后端 409）
async function handleDelete(row: TestCombo) {
  try {
    await deleteCombos({ ids: [row.id!] });
    notification.success({ message: $t('ui.notification.delete_success') });
    await gridApi.reload();
  } catch (error) {
    notification.error({
      message: bizErrMsg(error, $t('ui.notification.delete_failed')),
    });
  }
}

// 使用情况抽屉
const [Usage, usageApi] = useVbenDrawer({ connectedComponent: UsageDrawer });
function openUsage(row: TestCombo) {
  usageApi.setData({ row });
  usageApi.open();
}

// 复制：默认名"{源名}-副本"
function openCopyModal(row: TestCombo) {
  copyModal.row = row;
  copyModal.name = `${row.name ?? ''}-副本`;
  copyModal.open = true;
}
async function confirmCopy() {
  try {
    await copyCombo({ sourceId: copyModal.row.id, name: copyModal.name });
    notification.success({ message: $t('ui.notification.create_success') });
    copyModal.open = false;
    await gridApi.reload();
  } catch (error) {
    notification.error({
      message: bizErrMsg(error, $t('ui.notification.create_failed')),
    });
  }
}

// 转模板：默认名"{源名}-模板"
function openTemplateModal(row: TestCombo) {
  templateModal.row = row;
  templateModal.name = `${row.name ?? ''}-模板`;
  templateModal.open = true;
}
async function confirmSaveAsTemplate() {
  try {
    await saveAsTemplate({
      sourceId: templateModal.row.id,
      name: templateModal.name,
    });
    notification.success({ message: $t('ui.notification.create_success') });
    templateModal.open = false;
    await gridApi.reload();
  } catch (error) {
    notification.error({
      message: bizErrMsg(error, $t('ui.notification.create_failed')),
    });
  }
}

// 从模板创建：拉取模板列表
async function openFromTemplateModal() {
  const res = await fetchListTestCombos(
    new PaginationQuery({
      formValues: { is_template: 'true' },
      paging: { page: 1, pageSize: 999 },
    }),
  );
  fromTemplateModal.templates = (res.items ?? []).map((i: any) => ({
    label: i.name,
    value: i.id,
  }));
  fromTemplateModal.templateId = undefined;
  fromTemplateModal.name = '';
  fromTemplateModal.open = true;
}
async function confirmFromTemplate() {
  if (!fromTemplateModal.templateId || !fromTemplateModal.name) {
    notification.warning({ message: $t('ui.placeholder.input') });
    return;
  }
  try {
    const resp: any = await fromTemplate({
      templateId: fromTemplateModal.templateId,
      name: fromTemplateModal.name,
    });
    // 停用条目警告清单
    const disabled = resp?.disabledItemIds ?? [];
    notification.success({
      message: $t('ui.notification.create_success'),
      description:
        disabled.length > 0
          ? `模板含 ${disabled.length} 个停用条目，发布时将校验`
          : undefined,
    });
    fromTemplateModal.open = false;
    await gridApi.reload();
  } catch (error) {
    notification.error({
      message: bizErrMsg(error, $t('ui.notification.create_failed')),
    });
  }
}
</script>

<template>
  <Page auto-content-height>
    <Grid :table-title="$t('menu.tst.testCombo')">
      <template #toolbar-tools>
        <a-button class="mr-2" type="primary" @click="handleCreate">
          {{ $t('page.tst.combo.button.create') }}
        </a-button>
        <a-button class="mr-2" @click="openFromTemplateModal">
          {{ $t('page.tst.combo.button.fromTemplate') }}
        </a-button>
      </template>
      <template #status="{ row }">
        <a-tag :color="comboStatusToColor(row.status)">
          {{ comboStatusToName(row.status) }}
        </a-tag>
      </template>
      <template #isEnabled="{ row }">
        <a-tag :color="enableBoolToColor(row.isEnabled)">
          {{ enableBoolToName(row.isEnabled) }}
        </a-tag>
      </template>
      <template #isTemplate="{ row }">
        <a-tag v-if="row.isTemplate" color="purple">模板</a-tag>
        <span v-else>-</span>
      </template>
      <template #sourceType="{ row }">
        {{ comboSourceTypeToName(row.sourceType) }}
      </template>
      <template #isPreset="{ row }">
        <a-tag v-if="row.isPreset" color="#FA8C16">预置</a-tag>
        <span v-else>-</span>
      </template>
      <template #action="{ row }">
        <a-space :size="0">
          <!-- 编排条目：LOCKED/预置隐藏 -->
          <a-tooltip :title="$t('page.tst.combo.button.editItems')">
            <a-button
              v-if="!locked(row)"
              type="link"
              :icon="h(LucideLink)"
              @click.stop="handleEditItems(row)"
            />
          </a-tooltip>
          <!-- 编辑元信息 -->
          <a-button
            v-if="!locked(row)"
            type="link"
            :icon="h(LucideFilePenLine)"
            @click.stop="handleEdit(row)"
          />
          <!-- 发布 -->
          <a-popconfirm
            v-if="canPublish(row)"
            :cancel-text="$t('ui.button.cancel')"
            :ok-text="$t('ui.button.ok')"
            :title="`${$t('page.tst.combo.button.publish')}?`"
            @confirm="handlePublish(row)"
          >
            <a-button type="link" @click.stop>
              {{ $t('page.tst.combo.button.publish') }}
            </a-button>
          </a-popconfirm>
          <!-- 撤回 -->
          <a-popconfirm
            v-if="canUnpublish(row)"
            :cancel-text="$t('ui.button.cancel')"
            :ok-text="$t('ui.button.ok')"
            :title="`${$t('page.tst.combo.button.unpublish')}?`"
            @confirm="handleUnpublish(row)"
          >
            <a-button type="link" @click.stop>
              {{ $t('page.tst.combo.button.unpublish') }}
            </a-button>
          </a-popconfirm>
          <!-- 更多：复制 / 转模板（模板行隐藏）/ 使用情况 -->
          <a-dropdown>
            <a-button
              type="link"
              :icon="h(LucideEllipsisVertical)"
              @click.stop
            />
            <template #overlay>
              <a-menu>
                <a-menu-item @click="openCopyModal(row)">
                  {{ $t('page.tst.combo.button.copy') }}
                </a-menu-item>
                <a-menu-item
                  v-if="!row.isTemplate && !row.isPreset"
                  @click="openTemplateModal(row)"
                >
                  {{ $t('page.tst.combo.button.saveAsTemplate') }}
                </a-menu-item>
                <a-menu-divider />
                <a-menu-item @click="openUsage(row)">
                  {{ $t('page.tst.combo.button.usage') }}
                </a-menu-item>
              </a-menu>
            </template>
          </a-dropdown>
          <!-- 删除：LOCKED/预置隐藏 -->
          <a-popconfirm
            v-if="!locked(row)"
            :cancel-text="$t('ui.button.cancel')"
            :ok-text="$t('ui.button.ok')"
            :title="
              $t('ui.text.do_you_want_delete', {
                moduleName: $t('page.tst.combo.moduleName'),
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

    <!-- 复制 -->
    <a-modal
      v-model:open="copyModal.open"
      :title="$t('page.tst.combo.button.copy')"
      :ok-text="$t('ui.button.ok')"
      :cancel-text="$t('ui.button.cancel')"
      @ok="confirmCopy"
    >
      <a-form layout="vertical">
        <a-form-item :label="$t('page.tst.combo.name')">
          <a-input v-model:value="copyModal.name" allow-clear />
        </a-form-item>
      </a-form>
    </a-modal>

    <!-- 转模板 -->
    <a-modal
      v-model:open="templateModal.open"
      :title="$t('page.tst.combo.button.saveAsTemplate')"
      :ok-text="$t('ui.button.ok')"
      :cancel-text="$t('ui.button.cancel')"
      @ok="confirmSaveAsTemplate"
    >
      <a-form layout="vertical">
        <a-form-item :label="$t('page.tst.combo.name')">
          <a-input v-model:value="templateModal.name" allow-clear />
        </a-form-item>
      </a-form>
    </a-modal>

    <!-- 从模板创建 -->
    <a-modal
      v-model:open="fromTemplateModal.open"
      :title="$t('page.tst.combo.button.fromTemplate')"
      :ok-text="$t('ui.button.ok')"
      :cancel-text="$t('ui.button.cancel')"
      @ok="confirmFromTemplate"
    >
      <a-form layout="vertical">
        <a-form-item label="模板">
          <a-select
            v-model:value="fromTemplateModal.templateId"
            show-search
            allow-clear
            :options="fromTemplateModal.templates"
            :placeholder="$t('ui.placeholder.select')"
            :filter-option="
              (input: string, option: any) =>
                option.label.toLowerCase().includes(input.toLowerCase())
            "
          />
        </a-form-item>
        <a-form-item :label="$t('page.tst.combo.name')">
          <a-input
            v-model:value="fromTemplateModal.name"
            allow-clear
            :placeholder="$t('ui.placeholder.input')"
          />
        </a-form-item>
      </a-form>
    </a-modal>

    <!-- 使用情况 -->
    <Usage />
  </Page>
</template>
