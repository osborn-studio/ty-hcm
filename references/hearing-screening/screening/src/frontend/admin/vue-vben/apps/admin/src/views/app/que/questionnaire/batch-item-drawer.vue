<script lang="ts" setup>
import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import {
  fetchListProblems,
  PaginationQuery,
  useCreateQuestionnaireItem,
} from '#/api';

// 批量挂载：逐题调用既有 CreateItem 接口（后端单条挂载已含锁校验/版本递增/去重）。
// 后端暂未暴露批量 RPC，此处前端顺序提交并聚合结果，单条失败不阻断其余。
const { mutateAsync: createQuestionnaireItem } = useCreateQuestionnaireItem();

// 抽屉传入数据：questionnaireId + mountedProblemIds（已挂载题目，候选区过滤）
const data = ref<{
  mountedProblemIds?: number[];
  questionnaireId?: number;
}>({});

const candidates = ref<{ id: number; title: string }[]>([]);
const selectedIds = ref<number[]>([]);

const columns = [{ title: '题目', dataIndex: 'title' }];

const [Drawer, drawerApi] = useVbenDrawer({
  onCancel() {
    drawerApi.close();
  },

  onOpenChange(isOpen: boolean) {
    if (isOpen) {
      openHandler();
    }
  },

  async onConfirm() {
    await submit();
  },
});

// 抽屉打开：复位选择并拉取候选题目（排除已挂载）
function openHandler() {
  data.value = drawerApi.getData() ?? {};
  selectedIds.value = [];
  loadCandidates();
  setLoading(false);
}

// 拉取启用题目，过滤已挂载 problemId（避免必然 409 already mounted）
async function loadCandidates() {
  try {
    const result = await fetchListProblems(
      new PaginationQuery({
        paging: { page: 1, pageSize: 999 },
        formValues: { isEnabled: 'true' },
      }),
    );
    const mounted = new Set(data.value.mountedProblemIds ?? []);
    candidates.value = (result.items ?? [])
      .map((p: any) => ({ id: Number(p.id), title: p.title ?? '' }))
      .filter((p) => !mounted.has(p.id));
  } catch {
    candidates.value = [];
  }
}

// 行多选（antd Table 自带表头全选，即一键勾选全部候选题目）
const rowSelection = computed(() => ({
  selectedRowKeys: selectedIds.value,
  onChange: (keys: any[]) => {
    selectedIds.value = keys.map(Number);
  },
}));

// 单题挂载：成功返回空串，失败返回错误原因（供批量循环聚合）
async function mountOne(problemId: number, sortOrder: number): Promise<string> {
  try {
    await createQuestionnaireItem({
      questionnaireId: data.value.questionnaireId!,
      problemId,
      required: false,
      sortOrder,
      overrideTitle: '',
      overrideConfig: '',
    });
    return '';
  } catch (error: any) {
    return error?.response?.data?.message || error?.message || '';
  }
}

// 顺序挂载全部已选题目：sortOrder 按 (i+1)*10 递增，逐题捕获错误聚合
async function mountSelected(
  idToTitle: Map<number, string>,
): Promise<{ failed: { title: string; reason: string }[]; ok: number }> {
  let ok = 0;
  const failed: { title: string; reason: string }[] = [];
  for (let i = 0; i < selectedIds.value.length; i++) {
    const id = selectedIds.value[i]!;
    const reason = await mountOne(id, (i + 1) * 10);
    if (reason) failed.push({ title: idToTitle.get(id) ?? `#${id}`, reason });
    else ok++;
  }
  return { ok, failed };
}

// 批量结果通知：全成功关闭抽屉，部分失败保留抽屉并展示明细
function notifyBatchResult(
  ok: number,
  failed: { title: string; reason: string }[],
  total: number,
) {
  if (failed.length === 0) {
    notification.success({ message: `批量挂载成功（${ok}/${total}）` });
    drawerApi.close();
    return;
  }
  // 成功挂载的题目由编辑器 onOpenChange 重拉刷新，抽屉保留供用户处置失败项
  notification.warning({
    message: `批量挂载完成（成功 ${ok}/${total}，失败 ${failed.length}）`,
    description: failed.map((f) => `${f.title}: ${f.reason}`).join('；'),
  });
}

// 提交：空选拦截 → 顺序挂载 → 按结果通知
async function submit() {
  if (selectedIds.value.length === 0) {
    notification.warning({ message: '请至少勾选一道题目' });
    return;
  }
  setLoading(true);
  const idToTitle = new Map(candidates.value.map((c) => [c.id, c.title]));
  const { ok, failed } = await mountSelected(idToTitle);
  setLoading(false);
  notifyBatchResult(ok, failed, selectedIds.value.length);
}

function setLoading(loading: boolean) {
  drawerApi.setState({ loading });
}
</script>

<template>
  <Drawer title="批量挂载题目">
    <a-table
      row-key="id"
      size="small"
      :columns="columns"
      :data-source="candidates"
      :row-selection="rowSelection"
      :pagination="false"
    >
      <template #emptyText>
        {{ $t('ui.notification.no_data') }}
      </template>
    </a-table>
  </Drawer>
</template>
