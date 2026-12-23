<script lang="ts" setup>
import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { fetchTestCombo } from '#/api';
import { apiClient } from '#/api/client';

const data = ref();
const loading = ref(false);
const usage = ref<{
  activities: any[];
  degraded: boolean;
  totalSubjectCount: string;
}>({ activities: [], totalSubjectCount: '0', degraded: false });

// 加载使用情况
async function loadUsage(id: number) {
  loading.value = true;
  try {
    const resp: any = await apiClient.tstTestComboService.GetUsage({ id });
    usage.value = {
      activities: resp?.activities ?? [],
      totalSubjectCount: resp?.totalSubjectCount ?? '0',
      degraded: resp?.degraded ?? false,
    };
  } finally {
    loading.value = false;
  }
}

const [Drawer, drawerApi] = useVbenDrawer({
  onOpenChange(isOpen: boolean) {
    if (!isOpen) return;
    data.value = drawerApi.getData<Record<string, any>>();
    // 兜底：确保组合存在
    void fetchTestCombo;
    if (data.value?.row?.id) {
      void loadUsage(data.value.row.id);
    }
  },
});
</script>

<template>
  <Drawer :title="$t('page.tst.usage.title')">
    <a-spin :spinning="loading">
      <!-- 降级形态：活动/检测模块未启用 -->
      <a-alert
        v-if="usage.degraded"
        type="info"
        :message="$t('page.tst.usage.degradedTip')"
        class="mb-3"
      />
      <div v-else class="mb-3">
        {{ $t('page.tst.usage.total') }}: {{ usage.totalSubjectCount }}
      </div>
      <div
        v-for="a in usage.activities"
        :key="a.activityId"
        class="mb-2 rounded border border-solid border-gray-100 p-2"
      >
        <div class="font-medium">{{ a.activityName }}</div>
        <div class="text-xs text-gray-500">
          {{ $t('page.tst.usage.sessionRange') }}: {{ a.sessionRange }} ·
          {{ $t('page.tst.usage.subjectCount') }}: {{ a.subjectCount }}
        </div>
      </div>
      <div
        v-if="!usage.degraded && usage.activities.length === 0"
        class="py-6 text-center text-gray-400"
      >
        {{ $t('page.tst.usage.degradedTip') }}
      </div>
    </a-spin>
  </Drawer>
</template>
