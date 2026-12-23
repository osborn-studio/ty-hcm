<script lang="ts" setup>
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { questionnaireservicev1_Questionnaire as Questionnaire } from '#/api';

import { h, reactive } from 'vue';

import { Page, useVbenDrawer, type VbenFormProps } from '@vben/common-ui';
import {
  LucideEllipsisVertical,
  LucideFilePenLine,
  LucideTrash2,
} from '@vben/icons';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchListQuestionnaires,
  PaginationQuery,
  questionnaireStatusToColor,
  questionnaireStatusToName,
  sourceTypeToName,
  useCopyQuestionnaire,
  useDeleteQuestionnaire,
  useFromTemplate,
  usePublishQuestionnaire,
  useSaveAsTemplate,
  useUnpublishQuestionnaire,
} from '#/api';
import { $t } from '#/locales';
import { router } from '#/router';

import QuestionnaireDrawer from './questionnaire-drawer.vue';
import UsageDrawer from './usage-drawer.vue';

// 生命周期与自定义动作 hooks（由任务 0002 提供）
const { mutateAsync: deleteQuestionnaire } = useDeleteQuestionnaire();
const { mutateAsync: publishQuestionnaire } = usePublishQuestionnaire();
const { mutateAsync: unpublishQuestionnaire } = useUnpublishQuestionnaire();
const { mutateAsync: copyQuestionnaire } = useCopyQuestionnaire();
const { mutateAsync: saveAsTemplate } = useSaveAsTemplate();
const { mutateAsync: fromTemplate } = useFromTemplate();

// 搜索表单：仅按问卷名称检索
const formOptions: VbenFormProps = {
  collapsed: false,
  showCollapseButton: false,
  submitOnEnter: true,
  schema: [
    {
      component: 'Input',
      fieldName: 'name',
      label: $t('page.que.questionnaire.name'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
  ],
};

const gridOptions: VxeGridProps<Questionnaire> = {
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
  },
  proxyConfig: {
    ajax: {
      query: async ({ page }, formValues) => {
        return await fetchListQuestionnaires(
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
    {
      title: $t('page.que.questionnaire.name'),
      field: 'name',
      minWidth: 180,
    },
    {
      title: $t('page.que.questionnaire.status'),
      field: 'status',
      slots: { default: 'status' },
      width: 100,
    },
    {
      title: $t('page.que.questionnaire.isTemplate'),
      field: 'isTemplate',
      slots: { default: 'isTemplate' },
      width: 90,
    },
    {
      title: $t('page.que.questionnaire.sourceType'),
      field: 'sourceType',
      slots: { default: 'sourceType' },
      width: 110,
    },
    {
      title: $t('page.que.questionnaire.structVersion'),
      field: 'structVersion',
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
      width: 220,
    },
  ],
};

const [Grid, gridApi] = useVbenVxeGrid({ gridOptions, formOptions });

// 新建问卷壳抽屉（0009 提供）：创建成功后由抽屉内部跳转编辑器，关闭后重载列表
const [Drawer, drawerApi] = useVbenDrawer({
  connectedComponent: QuestionnaireDrawer,

  onOpenChange(isOpen: boolean) {
    if (!isOpen) {
      gridApi.reload();
    }
  },
});

// 使用情况抽屉（0009 提供）
const [Usage, usageApi] = useVbenDrawer({
  connectedComponent: UsageDrawer,
});

// 复制 / 转模板 / 从模板创建 名称输入模态框状态
const copyModal = reactive({
  open: false,
  row: {} as Questionnaire,
  name: '',
});
const templateModal = reactive({
  open: false,
  row: {} as Questionnaire,
  name: '',
});
const fromTemplateModal = reactive({
  open: false,
  templateId: undefined as number | undefined,
  name: '',
  templates: [] as { label: string; value: number }[],
});

// 提取后端错误描述（不吞原因）
function backendMessage(e: any): string {
  return e?.response?.data?.message || e?.message || '';
}

// LOCKED 终态：禁编辑/发布/撤回/删除，仅留复制/转模板/使用情况
function isLocked(row: Questionnaire) {
  return row.status === 'LOCKED';
}

// 发布条件：DRAFT 且非模板（模板恒为 DRAFT，永不发布）
function canPublish(row: Questionnaire) {
  return row.status === 'DRAFT' && row.isTemplate !== true;
}

// 撤回条件：仅 PUBLISHED
function canUnpublish(row: Questionnaire) {
  return row.status === 'PUBLISHED';
}

/* 新建：开新建壳抽屉 */
function handleCreate() {
  drawerApi.open();
}

/* 编辑 → 跳转问卷编辑器（路由由任务 0004 注册） */
function handleEdit(row: Questionnaire) {
  router.push(`/que/questionnaire/${row.id}/editor`);
}

/* 发布 */
async function handlePublish(row: Questionnaire) {
  try {
    await publishQuestionnaire({ id: row.id! });
    notification.success({
      message: $t('page.que.notification.publish_success'),
    });
    await gridApi.reload();
  } catch (error: any) {
    // 错误分流：tip 用通用失败文案，description 附后端原因
    notification.error({
      message: $t('page.que.notification.publish_failed'),
      description: backendMessage(error),
    });
  }
}

/* 撤回 */
async function handleUnpublish(row: Questionnaire) {
  try {
    await unpublishQuestionnaire({ id: row.id! });
    notification.success({
      message: $t('page.que.notification.unpublish_success'),
    });
    await gridApi.reload();
  } catch (error: any) {
    notification.error({
      message: $t('page.que.notification.unpublish_failed'),
      description: backendMessage(error),
    });
  }
}

/* 打开复制模态框，默认名 `${源名}_副本` */
function openCopyModal(row: Questionnaire) {
  copyModal.row = row;
  copyModal.name = `${row.name ?? ''}_副本`;
  copyModal.open = true;
}

/* 确认复制（同名冲突由后端 409，前端统一错误提示） */
async function confirmCopy() {
  if (!copyModal.name) {
    notification.warning({ message: $t('page.que.text.copyName') });
    return;
  }
  try {
    await copyQuestionnaire({
      sourceId: copyModal.row.id!,
      name: copyModal.name,
    });
    notification.success({
      message: $t('page.que.notification.copy_success'),
    });
    copyModal.open = false;
    await gridApi.reload();
  } catch (error: any) {
    notification.error({
      message: $t('page.que.notification.copy_failed'),
      description: backendMessage(error),
    });
  }
}

/* 打开转模板模态框，默认名 `${源名}_模板` */
function openTemplateModal(row: Questionnaire) {
  templateModal.row = row;
  templateModal.name = `${row.name ?? ''}_模板`;
  templateModal.open = true;
}

/* 确认转模板（锁定态亦允许） */
async function confirmSaveAsTemplate() {
  if (!templateModal.name) {
    notification.warning({ message: $t('page.que.text.templateName') });
    return;
  }
  try {
    await saveAsTemplate({
      sourceId: templateModal.row.id!,
      name: templateModal.name,
    });
    notification.success({
      message: $t('page.que.notification.saveAsTemplate_success'),
    });
    templateModal.open = false;
    await gridApi.reload();
  } catch (error: any) {
    notification.error({
      message: $t('page.que.notification.saveAsTemplate_failed'),
      description: backendMessage(error),
    });
  }
}

/* 从模板创建：拉取模板列表后开模态框（过滤 is_template=true） */
async function openFromTemplateModal() {
  const res = await fetchListQuestionnaires(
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

/* 确认从模板创建（模板与名称均必填） */
async function confirmFromTemplate() {
  if (!fromTemplateModal.templateId || !fromTemplateModal.name) {
    notification.warning({ message: $t('page.que.text.fromTemplateName') });
    return;
  }
  try {
    await fromTemplate({
      templateId: fromTemplateModal.templateId,
      name: fromTemplateModal.name,
    });
    notification.success({
      message: $t('page.que.notification.fromTemplate_success'),
    });
    fromTemplateModal.open = false;
    await gridApi.reload();
  } catch (error: any) {
    notification.error({
      message: $t('page.que.notification.fromTemplate_failed'),
      description: backendMessage(error),
    });
  }
}

/* 使用情况：传入当前行 */
function openUsage(row: Questionnaire) {
  usageApi.setData({ row });
  usageApi.open();
}

/* 删除：批量语义，传 ids 数组（LOCKED 不可删，按钮已隐藏） */
async function handleDelete(row: Questionnaire) {
  try {
    await deleteQuestionnaire({ ids: [row.id!] });
    notification.success({ message: $t('ui.notification.delete_success') });
    await gridApi.reload();
  } catch (error: any) {
    notification.error({
      message: $t('ui.notification.delete_failed'),
      description: backendMessage(error),
    });
  }
}
</script>

<template>
  <Page auto-content-height>
    <Grid :table-title="$t('page.que.questionnaire.listTitle')">
      <template #toolbar-tools>
        <a-button class="mr-2" type="primary" @click="handleCreate">
          {{ $t('page.que.button.create') }}
        </a-button>
        <a-button class="mr-2" @click="openFromTemplateModal">
          {{ $t('page.que.button.fromTemplate') }}
        </a-button>
      </template>
      <template #status="{ row }">
        <a-tag :color="questionnaireStatusToColor(row.status)">
          {{ questionnaireStatusToName(row.status) }}
        </a-tag>
      </template>
      <template #isTemplate="{ row }">
        <a-tag v-if="row.isTemplate" color="purple">
          {{ $t('page.que.tag.template') }}
        </a-tag>
        <span v-else>-</span>
      </template>
      <template #sourceType="{ row }">
        {{ sourceTypeToName(row.sourceType) }}
      </template>
      <template #action="{ row }">
        <a-space :size="0">
          <!-- 编辑：LOCKED 隐藏 -->
          <a-tooltip v-if="!isLocked(row)" :title="$t('page.que.button.edit')">
            <a-button
              type="link"
              :icon="h(LucideFilePenLine)"
              @click.stop="handleEdit(row)"
            />
          </a-tooltip>
          <!-- 发布：仅 DRAFT 且非模板，popconfirm -->
          <a-tooltip v-if="canPublish(row)" :title="$t('page.que.button.publish')">
            <a-popconfirm
              :cancel-text="$t('ui.button.cancel')"
              :ok-text="$t('ui.button.ok')"
              :title="$t('page.que.text.do_you_want_publish')"
              @confirm="handlePublish(row)"
            >
              <a-button type="link" @click.stop>
                {{ $t('page.que.button.publish') }}
              </a-button>
            </a-popconfirm>
          </a-tooltip>
          <!-- 撤回：仅 PUBLISHED，popconfirm -->
          <a-tooltip v-if="canUnpublish(row)" :title="$t('page.que.button.unpublish')">
            <a-popconfirm
              :cancel-text="$t('ui.button.cancel')"
              :ok-text="$t('ui.button.ok')"
              :title="$t('page.que.text.do_you_want_unpublish')"
              @confirm="handleUnpublish(row)"
            >
              <a-button type="link" @click.stop>
                {{ $t('page.que.button.unpublish') }}
              </a-button>
            </a-popconfirm>
          </a-tooltip>
          <!-- 更多：复制 / 转模板（模板行隐藏）/ 使用情况 -->
          <a-tooltip :title="$t('page.que.button.more')">
            <a-dropdown>
              <a-button
                type="link"
                :icon="h(LucideEllipsisVertical)"
                @click.stop
              />
              <template #overlay>
                <a-menu>
                  <a-menu-item @click="openCopyModal(row)">
                    {{ $t('page.que.button.copy') }}
                  </a-menu-item>
                  <a-menu-item
                    v-if="!row.isTemplate"
                    @click="openTemplateModal(row)"
                  >
                    {{ $t('page.que.button.saveAsTemplate') }}
                  </a-menu-item>
                  <a-menu-divider />
                  <a-menu-item @click="openUsage(row)">
                    {{ $t('page.que.button.usage') }}
                  </a-menu-item>
                </a-menu>
              </template>
            </a-dropdown>
          </a-tooltip>
          <!-- 删除：LOCKED 隐藏，popconfirm 批量 -->
          <a-tooltip v-if="!isLocked(row)" :title="$t('page.que.button.delete')">
            <a-popconfirm
              :cancel-text="$t('ui.button.cancel')"
              :ok-text="$t('ui.button.ok')"
              :title="
                $t('ui.text.do_you_want_delete', {
                  moduleName: $t('page.que.moduleName'),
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

    <!-- 新建问卷壳抽屉 -->
    <Drawer />

    <!-- 复制问卷 -->
    <a-modal
      v-model:open="copyModal.open"
      :title="$t('page.que.button.copy')"
      :ok-text="$t('ui.button.ok')"
      :cancel-text="$t('ui.button.cancel')"
      @ok="confirmCopy"
    >
      <a-form layout="vertical">
        <a-form-item :label="$t('page.que.text.copyName')">
          <a-input v-model:value="copyModal.name" allow-clear />
        </a-form-item>
      </a-form>
    </a-modal>

    <!-- 转模板 -->
    <a-modal
      v-model:open="templateModal.open"
      :title="$t('page.que.button.saveAsTemplate')"
      :ok-text="$t('ui.button.ok')"
      :cancel-text="$t('ui.button.cancel')"
      @ok="confirmSaveAsTemplate"
    >
      <a-form layout="vertical">
        <a-form-item :label="$t('page.que.text.templateName')">
          <a-input v-model:value="templateModal.name" allow-clear />
        </a-form-item>
      </a-form>
    </a-modal>

    <!-- 从模板创建 -->
    <a-modal
      v-model:open="fromTemplateModal.open"
      :title="$t('page.que.button.fromTemplate')"
      :ok-text="$t('ui.button.ok')"
      :cancel-text="$t('ui.button.cancel')"
      @ok="confirmFromTemplate"
    >
      <a-form layout="vertical">
        <a-form-item :label="$t('page.que.text.fromTemplateName')">
          <a-select
            v-model:value="fromTemplateModal.templateId"
            show-search
            allow-clear
            :options="fromTemplateModal.templates"
            :placeholder="$t('page.que.placeholder.selectTemplate')"
            :filter-option="
              (input: string, option: any) =>
                option.label.toLowerCase().includes(input.toLowerCase())
            "
          />
        </a-form-item>
        <a-form-item :label="$t('page.que.questionnaire.name')">
          <a-input
            v-model:value="fromTemplateModal.name"
            allow-clear
            :placeholder="$t('ui.placeholder.input')"
          />
        </a-form-item>
      </a-form>
    </a-modal>

    <!-- 使用情况抽屉 -->
    <Usage />
  </Page>
</template>
