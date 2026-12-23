<script lang="ts" setup>
import type { UseQueryOptions } from '@tanstack/vue-query';

import type {
  questionnaireservicev1_Questionnaire as Questionnaire,
  questionnaireservicev1_GetQuestionnaireUsageRequest,
  questionnaireservicev1_QuestionnaireUsageResponse,
} from '#/api';

import { computed, reactive, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import dayjs from 'dayjs';

import { useListQuestionnaireUsage } from '#/api';

// 当前问卷 id（开抽屉时由列表行传入）——使用生成层请求类型（C9-3）
const req = reactive<questionnaireservicev1_GetQuestionnaireUsageRequest>({
  id: 0,
});
// 抽屉开合状态（驱动查询 enabled）
const drawerOpen = ref(false);

// 使用情况查询（vue-query v5：useQuery 已移除 onError 回调；
// 查询失败时 data 为 undefined → isDegraded 命中，由下方 a-alert 显示降级提示。
// enabled 用 ref 门控，类型按 vue-query 运行期契约收敛）
const usageOptions = {
  enabled: drawerOpen,
} as UseQueryOptions<questionnaireservicev1_QuestionnaireUsageResponse, Error>;
const { data, isFetching } = useListQuestionnaireUsage(req, usageOptions);

// 响应字段（QuestionnaireUsageResponse：isUsed/referencedActivityCount/answerCount/sessions/nextPageToken）
const isUsed = computed(() => data.value?.isUsed === true);
const referencedActivityCount = computed(
  () => data.value?.referencedActivityCount ?? 0,
);
const answerCount = computed(() => data.value?.answerCount ?? 0);
const sessions = computed(() => data.value?.sessions ?? []);

// 降级提示：ACT/DAT 未上线或确实无引用时，两项均为 0（AC-05）
const isDegraded = computed(
  () => referencedActivityCount.value === 0 && answerCount.value === 0,
);

// 场次明细列（QuestionnaireUsageSession：activityId/activityName/answerCount/lastAnsweredAt）
const sessionColumns = computed(() => [
  {
    title: $t('page.que.usage.activityName'),
    dataIndex: 'activityName',
    key: 'activityName',
    ellipsis: true,
  },
  {
    title: $t('page.que.usage.sessionAnswerCount'),
    dataIndex: 'answerCount',
    key: 'answerCount',
    width: 120,
  },
  {
    title: $t('page.que.usage.lastAnsweredAt'),
    dataIndex: 'lastAnsweredAt',
    key: 'lastAnsweredAt',
    width: 180,
    customRender: ({ value }: { value?: string }) =>
      value ? dayjs(value).format('YYYY-MM-DD HH:mm:ss') : '-',
  },
]);

const [Drawer, drawerApi] = useVbenDrawer({
  onCancel() {
    drawerApi.close();
  },

  // 只读视图：确认即关闭
  async onConfirm() {
    drawerApi.close();
  },

  onOpenChange(isOpen: boolean) {
    drawerOpen.value = isOpen;
    if (isOpen) {
      // 取列表行传入的 row，置问卷 id 触发查询
      const d = drawerApi.getData<{ row: Questionnaire }>();
      req.id = d?.row?.id ?? 0;
    }
  },
});
</script>

<template>
  <Drawer
    :title="$t('page.que.usage.title')"
    :footer="false"
    class="w-full max-w-[720px]"
  >
    <a-spin :spinning="isFetching">
      <a-descriptions :column="2" bordered size="small">
        <a-descriptions-item :label="$t('page.que.usage.isUsed')">
          <a-tag :color="isUsed ? '#52C41A' : '#86909C'">
            {{ isUsed ? $t('page.que.tag.used') : $t('page.que.tag.unused') }}
          </a-tag>
        </a-descriptions-item>
        <a-descriptions-item
          :label="$t('page.que.usage.referencedActivityCount')"
        >
          {{ referencedActivityCount }}
        </a-descriptions-item>
        <a-descriptions-item
          :label="$t('page.que.usage.answerCount')"
          :span="2"
        >
          {{ answerCount }}
        </a-descriptions-item>
      </a-descriptions>

      <!-- 降级/无数据提示（AC-05：ACT/DAT 未上线返回 0 不报错） -->
      <a-alert
        v-if="isDegraded"
        class="mt-3"
        type="info"
        show-icon
        :message="$t('page.que.usage.degradedNote')"
      />

      <div class="mt-4">
        <div class="mb-2 font-medium">
          {{ $t('page.que.usage.sessions') }}
        </div>
        <a-table
          :columns="sessionColumns"
          :data-source="sessions"
          :pagination="false"
          row-key="activityId"
          size="small"
          :locale="{ emptyText: $t('page.que.usage.noSessions') }"
        />
      </div>
    </a-spin>
  </Drawer>
</template>
