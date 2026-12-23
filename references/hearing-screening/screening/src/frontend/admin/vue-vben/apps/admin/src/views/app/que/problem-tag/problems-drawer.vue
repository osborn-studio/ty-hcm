<script lang="ts" setup>
import { h, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification, Tag } from 'ant-design-vue';

import {
  enableBoolToColor,
  enableBoolToName,
  fetchListProblemsByTag,
  type questionnaireservicev1_Problem as Problem,
  questionTypeToColor,
  questionTypeToName,
} from '#/api';

const data = ref<{ row?: Record<string, any> }>({});
const loading = ref(false);
const problems = ref<Problem[]>([]);
// 反查分页状态：服务端分页，展示 total 防静默截断
const page = ref(1);
const pageSize = ref(10);
const total = ref(0);

// antdv v4 Table 已移除按列名 slot 机制，改用 customRender + h(Tag) 渲染标签。
// 注意：render 函数里 h('a-tag') 字符串名不会解析到全局注册组件（与模板 <a-tag> 不同），
// 必须直接 import Tag 真实组件对象，否则整列渲染为空。
const columns = [
  {
    title: $t('ui.table.seq'),
    width: 60,
    customRender: ({ index }: { index: number }) => index + 1,
  },
  {
    title: $t('page.que.problem.title'),
    dataIndex: 'title',
    ellipsis: true,
  },
  {
    title: $t('page.que.problem.questionType'),
    dataIndex: 'questionType',
    width: 110,
    customRender: ({ record }: { record: Problem }) =>
      h(
        Tag,
        { color: questionTypeToColor(record.questionType) },
        () => questionTypeToName(record.questionType),
      ),
  },
  {
    title: $t('page.que.problemTag.isEnabled'),
    dataIndex: 'isEnabled',
    width: 100,
    customRender: ({ record }: { record: Problem }) =>
      h(
        Tag,
        { color: enableBoolToColor(record.isEnabled ?? false) },
        () => enableBoolToName(record.isEnabled ?? false),
      ),
  },
];

// 服务端分页拉取关联问题（租户隔离由后端 TenantPrivacy 保证，AC-21）
async function loadProblems(tagId: number) {
  loading.value = true;
  try {
    const res = await fetchListProblemsByTag({
      tagId,
      paging: { page: page.value, pageSize: pageSize.value, sorting: [] },
    });
    problems.value = res.items ?? [];
    // proto3 JSON 将 int64 序列化为字符串（如 "1"），antd Pagination 的 total 要 Number，否则告警
    total.value = Number(res.total ?? 0) || 0;
  } catch {
    notification.error({ message: $t('ui.notification.operation_failed') });
    problems.value = [];
    total.value = 0;
  } finally {
    loading.value = false;
  }
}

// 翻页/改变每页条数时重新拉取
function handlePageChange(p: { current?: number; pageSize?: number }) {
  if (p.current) page.value = p.current;
  if (p.pageSize) pageSize.value = p.pageSize;
  const tagId = data.value?.row?.id;
  if (tagId !== undefined && tagId !== null) {
    loadProblems(Number(tagId));
  }
}

const [Drawer, drawerApi] = useVbenDrawer({
  onOpenChange(isOpen: boolean) {
    if (isOpen) {
      data.value = drawerApi.getData<{ row: Record<string, any> }>();
      // 每次打开重置到第一页
      page.value = 1;
      total.value = 0;
      const tagId = data.value?.row?.id;
      if (tagId !== undefined && tagId !== null) {
        loadProblems(Number(tagId));
      }
    } else {
      problems.value = [];
      total.value = 0;
    }
  },
});

// 只读抽屉，隐藏底部确认/取消按钮
drawerApi.setState({ footer: false });
</script>

<template>
  <Drawer
    class="w-full max-w-[760px]"
    :title="
      $t('page.que.problemTag.title.viewProblems', { name: data.row?.name })
    "
  >
    <a-table
      :columns="columns"
      :data-source="problems"
      :loading="loading"
      :pagination="{
        current: page,
        pageSize,
        total,
        showSizeChanger: true,
        showTotal: (t: number) => `${t}`,
      }"
      :locale="{ emptyText: $t('page.que.problemTag.text.emptyProblems') }"
      row-key="id"
      size="small"
      @change="handlePageChange"
    />
  </Drawer>
</template>
