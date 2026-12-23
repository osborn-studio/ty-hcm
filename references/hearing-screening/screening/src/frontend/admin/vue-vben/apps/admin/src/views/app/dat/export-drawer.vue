<script lang="ts" setup>
import type { screeningservicev1_ExportTask as ExportTask } from '#/api';

import { onBeforeUnmount, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';
import dayjs from 'dayjs';

import {
  datExportStatusToColor,
  datExportStatusToName,
  fetchDatExport,
  fetchListDatExports,
  PaginationQuery,
  useCreateDatExport,
} from '#/api';
import { bizErrMsg } from '#/utils/biz-error';

// 导出记录抽屉（DAT-04）：仅本人任务（服务端强制）；进行中任务 2s 轮询；
// SUCCEEDED 即取即开预签名下载（15 分钟）；FAILED 可重新发起；产物清理后显示"已过期"。
const POLL_INTERVAL_MS = 2000;

const tasks = ref<ExportTask[]>([]);
const loadingList = ref(false);
let pollTimer: ReturnType<typeof setInterval> | undefined;

const { mutateAsync: createExport } = useCreateDatExport();

// 任务列表加载（默认创建时间倒序前 20 条）
async function loadTasks() {
  loadingList.value = true;
  try {
    const resp = await fetchListDatExports(
      new PaginationQuery({ paging: { page: 1, pageSize: 20 } }),
    );
    tasks.value = resp.items ?? [];
  } finally {
    loadingList.value = false;
  }
}

// 存在进行中任务时保持 2s 轮询（契约 §4.3 建议值），否则停表
function schedulePolling() {
  stopPolling();
  pollTimer = setInterval(async () => {
    await loadTasks();
    const active = tasks.value.some(
      (t) => t.status === 'PENDING' || t.status === 'RUNNING',
    );
    if (!active) stopPolling();
  }, POLL_INTERVAL_MS);
}

function stopPolling() {
  if (pollTimer) {
    clearInterval(pollTimer);
    pollTimer = undefined;
  }
}

// 下载：重新取详情获得新鲜预签名地址（防列表放置超时），即取即开
async function handleDownload(task: ExportTask) {
  const fresh = await fetchDatExport(task.id ?? 0);
  if (fresh.downloadUrl) {
    window.open(fresh.downloadUrl);
  } else {
    notification.warning({ message: $t('page.dat.export.expired') });
    await loadTasks();
  }
}

// 失败任务重新发起（同场次同条件走同一预检）
async function handleRetry(task: ExportTask) {
  try {
    await createExport({
      activityCode: task.activityCode ?? '',
      filterJson: task.filterJson,
    });
    notification.success({ message: $t('page.dat.export.created') });
    await loadTasks();
    schedulePolling();
  } catch (error: any) {
    // 400 超限 / 409 进行中：文案直出
    notification.error({
      message: bizErrMsg(error, $t('ui.notification.create_failed')),
    });
  }
}

// 时间列展示（RFC3339 → 本地时间）
function fmtTime(v?: string): string {
  return v ? dayjs(v).format('YYYY-MM-DD HH:mm:ss') : '—';
}

const [Drawer, drawerApi] = useVbenDrawer({
  onOpenChange(isOpen: boolean) {
    if (isOpen) {
      loadTasks();
      schedulePolling();
    } else {
      stopPolling();
    }
  },
});

defineExpose({ drawerApi });

onBeforeUnmount(stopPolling);
</script>

<template>
  <Drawer
    :footer="false"
    :title="$t('page.dat.export.records')"
    class="w-[720px]"
  >
    <a-spin :spinning="loadingList && tasks.length === 0">
      <a-empty v-if="tasks.length === 0" class="mt-8" />
      <a-table
        v-else
        :columns="[
          {
            dataIndex: 'activityCode',
            title: $t('page.dat.export.activityCode'),
          },
          { dataIndex: 'status', key: 'status', title: $t('ui.table.status') },
          { dataIndex: 'rowCount', title: $t('page.dat.export.rowCount') },
          { dataIndex: 'fileName', title: $t('page.dat.export.fileName') },
          {
            dataIndex: 'finishedAt',
            key: 'finishedAt',
            title: $t('page.dat.export.finishedAt'),
          },
          { key: 'action', title: $t('ui.table.action') },
        ]"
        :data-source="tasks"
        :pagination="false"
        row-key="id"
        size="small"
      >
        <template #bodyCell="{ column, record }">
          <!-- 状态标签（失败态附原因 tooltip） -->
          <template v-if="column.key === 'status'">
            <a-tooltip
              :title="
                record.status === 'FAILED' ? record.errorMessage : undefined
              "
            >
              <a-tag :color="datExportStatusToColor(record.status)">
                {{ datExportStatusToName(record.status) }}
              </a-tag>
            </a-tooltip>
          </template>
          <template v-else-if="column.key === 'finishedAt'">
            {{ fmtTime(record.finishedAt) }}
          </template>
          <template v-else-if="column.key === 'action'">
            <!-- 成功：下载（点击取详情签发新鲜地址,产物已清理则提示"已过期"）；失败：重新发起 -->
            <a-button
              v-if="record.status === 'SUCCEEDED'"
              size="small"
              type="link"
              @click="handleDownload(record)"
            >
              {{ $t('page.dat.export.download') }}
            </a-button>
            <a-button
              v-else-if="record.status === 'FAILED'"
              size="small"
              type="link"
              @click="handleRetry(record)"
            >
              {{ $t('page.dat.export.retry') }}
            </a-button>
          </template>
        </template>
      </a-table>
    </a-spin>
  </Drawer>
</template>
