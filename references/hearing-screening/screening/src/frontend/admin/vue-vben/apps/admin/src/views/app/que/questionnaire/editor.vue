<script lang="ts" setup>
import type {
  questionnaireservicev1_QuestionnaireItem as QuestionnaireItem,
  questionnaireservicev1_QuestionnaireDetailResponse,
} from '#/api';

import { computed, h, reactive, ref, watch } from 'vue';
import { useRoute } from 'vue-router';

import { Page, useVbenDrawer } from '@vben/common-ui';
import { LucideFilePenLine, LucideTrash2 } from '@vben/icons';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import {
  fetchListProblems,
  fetchQuestionnaire,
  PaginationQuery,
  useDeleteQuestionnaireItem,
  useUpdateQuestionnaire,
  useUpdateQuestionnaireItem,
} from '#/api';
import { router } from '#/router';

import BatchItemDrawer from './batch-item-drawer.vue';
import ItemDrawer from './item-drawer.vue';
import ScoringDrawer from './scoring-drawer.vue';

const route = useRoute();

const questionnaireId = computed(() => Number(route.params.id ?? 0));

const { mutateAsync: updateQuestionnaire } = useUpdateQuestionnaire();
const { mutateAsync: updateQuestionnaireItem } = useUpdateQuestionnaireItem();
const { mutateAsync: deleteQuestionnaireItem } = useDeleteQuestionnaireItem();

const detail = ref<questionnaireservicev1_QuestionnaireDetailResponse>();
const problemTitleMap = ref<Record<number, string>>({});
const loading = ref(false);

const questionnaire = computed(() => detail.value?.data);
const items = computed<QuestionnaireItem[]>(() => detail.value?.items ?? []);
const isLocked = computed(() => questionnaire.value?.status === 'LOCKED');

const formState = reactive({ description: '', name: '' });

const itemColumns = [
  { title: $t('page.que.editor.colSeq'), dataIndex: 'seq', width: 64 },
  { title: $t('page.que.editor.colTitle'), dataIndex: 'title' },
  {
    title: $t('page.que.editor.colRequired'),
    dataIndex: 'required',
    width: 90,
  },
  {
    title: $t('page.que.editor.colOverrideTitle'),
    dataIndex: 'overrideTitle',
    width: 200,
  },
  {
    title: $t('page.que.editor.colSortOrder'),
    dataIndex: 'sortOrder',
    width: 130,
  },
  {
    title: $t('page.que.editor.colAction'),
    dataIndex: 'action',
    fixed: 'right' as const,
    width: 130,
  },
];

// 409 乐观锁重试退避（S10-C2）
const RETRY_BACKOFFS = [200, 400, 800];

async function loadDetail() {
  if (!questionnaireId.value) return;
  loading.value = true;
  try {
    detail.value = await fetchQuestionnaire({ id: questionnaireId.value });
  } finally {
    loading.value = false;
  }
}

// 拉取启用题目，建 problemTitleMap（题干列兜底显示）
async function loadProblemTitles() {
  try {
    const res = await fetchListProblems(
      new PaginationQuery({
        paging: { page: 1, pageSize: 999 },
        formValues: { isEnabled: 'true' },
      }),
    );
    const map: Record<number, string> = {};
    for (const p of res.items ?? []) {
      map[Number(p.id)] = p.title ?? '';
    }
    problemTitleMap.value = map;
  } catch {
    problemTitleMap.value = {};
  }
}

watch(
  questionnaire,
  (q) => {
    formState.name = q?.name ?? '';
    formState.description = q?.description ?? '';
  },
  { immediate: true },
);

loadDetail();
loadProblemTitles();

const [ItemDrawerComp, itemDrawerApi] = useVbenDrawer({
  connectedComponent: ItemDrawer,

  onOpenChange(isOpen: boolean) {
    if (!isOpen) {
      loadDetail();
    }
  },
});

const [BatchItemDrawerComp, batchDrawerApi] = useVbenDrawer({
  connectedComponent: BatchItemDrawer,

  onOpenChange(isOpen: boolean) {
    // 批量挂载关闭后重拉，刷新已挂载列表与 structVersion
    if (!isOpen) {
      loadDetail();
    }
  },
});

const [ScoringDrawerComp, scoringDrawerApi] = useVbenDrawer({
  connectedComponent: ScoringDrawer,
});

// 打开计分配置抽屉（LOCKED 允许只读查看，PRD §4.13；只读由抽屉内 isLocked 控制）
function openScoring() {
  scoringDrawerApi.setData({
    questionnaireId: questionnaireId.value,
    locked: isLocked.value,
  });
  scoringDrawerApi.open();
}

// 打开挂载/编辑抽屉；create 时附 mountedProblemIds 排除已挂载（F3-EDITOR-ROBUST）
function openItemDrawer(create: boolean, row?: any) {
  itemDrawerApi.setData({
    create,
    questionnaireId: questionnaireId.value,
    mountedProblemIds: items.value.map((i) => Number(i.problemId)),
    row,
  });
  itemDrawerApi.open();
}

// 打开批量挂载抽屉；候选区排除已挂载题目
function openBatchItemDrawer() {
  batchDrawerApi.setData({
    questionnaireId: questionnaireId.value,
    mountedProblemIds: items.value.map((i) => Number(i.problemId)),
  });
  batchDrawerApi.open();
}

function goBack() {
  // 列表路由是复数 questionnaires（编辑器才是单数 questionnaire/:id/editor），
  // 写成 /que/questionnaire 会命中不到路由 → 静默失败，点了不返回
  router.push('/que/questionnaires');
}

// 构造元信息更新请求（抽函数保持 saveMeta 简短）
function buildMetaReq() {
  return {
    id: questionnaireId.value,
    values: {
      name: formState.name,
      description: formState.description,
      lockVersion: questionnaire.value?.lockVersion ?? 0,
    },
  };
}

// S10-C2：带 lockVersion + 409 stale 重试（最多 3 次，退避 200/400/800ms）
async function saveMeta() {
  if (isLocked.value) return;
  for (let attempt = 0; attempt < 3; attempt++) {
    try {
      await updateQuestionnaire(buildMetaReq());
      notification.success({ message: $t('ui.notification.update_success') });
      await loadDetail();
      return;
    } catch (error: any) {
      if (error?.status === 409 && attempt < 2) {
        // 乐观锁冲突：退避后重新拉取最新 lockVersion 再重放
        await new Promise((r) => setTimeout(r, RETRY_BACKOFFS[attempt]));
        await loadDetail();
        continue;
      }
      const msg: string =
        error?.response?.data?.message || error?.message || '';
      let tip = $t('ui.notification.update_failed');
      if (msg.includes('locked') || error?.status === 423) {
        tip = $t('page.que.editor.lockedBanner');
      }
      notification.error({ message: tip, description: msg });
      return;
    }
  }
}

// 必答开关切换
async function handleRequiredChange(
  record: QuestionnaireItem,
  checked: boolean,
) {
  if (isLocked.value) return;
  try {
    await updateQuestionnaireItem({
      id: Number(record.id),
      questionnaireId: questionnaireId.value,
      values: { required: checked },
    });
    notification.success({ message: $t('ui.notification.update_success') });
    await loadDetail();
  } catch (error: any) {
    await rollbackOnItemError(error);
  }
}

// 覆盖标题失焦保存
async function handleOverrideTitleSave(record: QuestionnaireItem) {
  if (isLocked.value) return;
  try {
    await updateQuestionnaireItem({
      id: Number(record.id),
      questionnaireId: questionnaireId.value,
      values: { overrideTitle: record.overrideTitle ?? '' },
    });
    notification.success({ message: $t('ui.notification.save_success') });
  } catch (error: any) {
    await rollbackOnItemError(error);
  }
}

// 上下移：三步换值法避唯一约束碰撞（F3-EDITOR-ROBUST，非原子回滚）
async function moveItem(index: number, direction: 'down' | 'up') {
  if (isLocked.value) return;
  const list = items.value;
  const target = direction === 'up' ? index - 1 : index + 1;
  if (
    index < 0 ||
    target < 0 ||
    index >= list.length ||
    target >= list.length
  ) {
    return;
  }
  const cur = list[index]!;
  const next = list[target]!;
  const curSort = Number(cur.sortOrder ?? index);
  const nextSort = Number(next.sortOrder ?? target);
  try {
    // 先把 cur 挪到大临时值，避开 sortOrder 唯一约束
    const tmp = curSort + 100_000;
    await updateQuestionnaireItem({
      id: Number(cur.id),
      questionnaireId: questionnaireId.value,
      values: { sortOrder: tmp },
    });
    await updateQuestionnaireItem({
      id: Number(next.id),
      questionnaireId: questionnaireId.value,
      values: { sortOrder: curSort },
    });
    await updateQuestionnaireItem({
      id: Number(cur.id),
      questionnaireId: questionnaireId.value,
      values: { sortOrder: nextSort },
    });
    notification.success({ message: $t('ui.notification.update_success') });
    await loadDetail();
  } catch (error: any) {
    // 非原子：失败立即回拉服务端真值
    await rollbackOnItemError(error);
  }
}

// 移除题目挂载
async function handleRemoveItem(record: QuestionnaireItem) {
  if (isLocked.value) return;
  try {
    await deleteQuestionnaireItem({
      id: Number(record.id),
      questionnaireId: questionnaireId.value,
    });
    notification.success({ message: $t('ui.notification.delete_success') });
    await loadDetail();
  } catch (error: any) {
    await rollbackOnItemError(error);
  }
}

// item 操作失败统一处理：读后端 message 分流 + 回拉服务端真值（F3-QUE08-ERR + F3-EDITOR-ROBUST）
async function rollbackOnItemError(e: any) {
  const msg: string = e?.response?.data?.message || e?.message || '';
  let tip = $t('ui.notification.update_failed');
  if (msg.includes('not available')) {
    tip = $t('page.que.editor.errorProblemNotAvailable');
  } else if (msg.includes('already mounted')) {
    tip = $t('page.que.editor.errorProblemAlreadyMounted');
  } else if (msg.includes('locked') || e?.status === 423) {
    tip = $t('page.que.editor.lockedBanner');
  }
  notification.error({ message: tip, description: msg });
  // 回拉恢复服务端真值，避免本地态与后端不一致
  await loadDetail();
}
</script>

<template>
  <Page auto-content-height>
    <a-spin :spinning="loading">
      <div class="mb-3 flex items-center">
        <a-button class="mr-2" @click="goBack">
          {{ $t('page.que.editor.back') }}
        </a-button>
        <span class="text-lg font-semibold">
          {{ $t('page.que.editor.title')
          }}{{ questionnaire?.name ? `：${questionnaire.name}` : '' }}
        </span>
      </div>

      <a-alert
        v-if="isLocked"
        class="mb-3"
        type="error"
        show-icon
        :message="$t('page.que.editor.lockedBanner')"
      />

      <a-card class="mb-3" :title="$t('page.que.editor.basicInfo')">
        <template #extra>
          <!-- S10-SV：只读展示结构版本（复用列表列同名字段键，单一事实源） -->
          <span class="text-gray-500">
            {{ $t('page.que.questionnaire.structVersion') }}：v{{
              questionnaire?.structVersion ?? '-'
            }}
          </span>
        </template>
        <!-- 用 flex 列 + gap 显式控制行间距，form-item 加 !mb-0 兜底，
             无论 antd 默认 margin 是否生效都锁定确定间距，不再挤压 -->
        <a-form class="flex flex-col gap-5" layout="vertical">
          <a-form-item
            class="!mb-0"
            :label="$t('page.que.editor.questionnaireName')"
          >
            <a-input v-model:value="formState.name" :disabled="isLocked" />
          </a-form-item>
          <a-form-item
            class="!mb-0"
            :label="$t('page.que.editor.questionnaireDesc')"
          >
            <a-textarea
              v-model:value="formState.description"
              :disabled="isLocked"
              :rows="2"
            />
          </a-form-item>
          <!-- self-start 抵消 flex 列默认 stretch，让按钮按内容宽度，不被拉满 -->
          <a-button
            class="self-start"
            type="primary"
            :disabled="isLocked"
            @click="saveMeta"
          >
            {{ $t('ui.button.save') }}
          </a-button>
        </a-form>
      </a-card>

      <a-card :title="$t('page.que.editor.itemList')">
        <template #extra>
          <a-button
            type="primary"
            :disabled="isLocked"
            @click="openItemDrawer(true)"
          >
            {{ $t('page.que.editor.mountItem') }}
          </a-button>
          <a-button
            class="ml-2"
            type="primary"
            ghost
            :disabled="isLocked"
            @click="openBatchItemDrawer"
          >
            批量挂载题目
          </a-button>
          <a-button class="ml-2" @click="openScoring">
            {{ $t('page.que.scoring.title') }}
          </a-button>
        </template>

        <a-table
          row-key="id"
          size="small"
          :columns="itemColumns"
          :data-source="items"
          :pagination="false"
        >
          <template #bodyCell="{ column, record, index }">
            <template v-if="column.dataIndex === 'seq'">
              {{ index + 1 }}
            </template>
            <template v-else-if="column.dataIndex === 'title'">
              {{
                record.overrideTitle ||
                problemTitleMap[Number(record.problemId)] ||
                `#${record.problemId}`
              }}
            </template>
            <template v-else-if="column.dataIndex === 'required'">
              <a-switch
                :checked="!!record.required"
                :disabled="isLocked"
                @change="(v: boolean) => handleRequiredChange(record, v)"
              />
            </template>
            <template v-else-if="column.dataIndex === 'overrideTitle'">
              <a-input
                v-model:value="record.overrideTitle"
                size="small"
                :disabled="isLocked"
                @blur="handleOverrideTitleSave(record)"
              />
            </template>
            <template v-else-if="column.dataIndex === 'sortOrder'">
              <a-space>
                <a-button
                  size="small"
                  :disabled="isLocked || index === 0"
                  @click="moveItem(index, 'up')"
                >
                  {{ $t('page.que.editor.moveUp') }}
                </a-button>
                <a-button
                  size="small"
                  :disabled="isLocked || index === items.length - 1"
                  @click="moveItem(index, 'down')"
                >
                  {{ $t('page.que.editor.moveDown') }}
                </a-button>
              </a-space>
            </template>
            <template v-else-if="column.dataIndex === 'action'">
              <a-button
                type="link"
                :icon="h(LucideFilePenLine)"
                :disabled="isLocked"
                @click="openItemDrawer(false, record)"
              />
              <a-popconfirm
                :cancel-text="$t('ui.button.cancel')"
                :ok-text="$t('ui.button.ok')"
                :title="$t('page.que.editor.removeItemConfirm')"
                @confirm="handleRemoveItem(record)"
              >
                <a-button
                  danger
                  type="link"
                  :icon="h(LucideTrash2)"
                  :disabled="isLocked"
                />
              </a-popconfirm>
            </template>
          </template>
        </a-table>
      </a-card>
    </a-spin>

    <ItemDrawerComp />
    <BatchItemDrawerComp />
    <ScoringDrawerComp />
  </Page>
</template>
