<script lang="ts" setup>
import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import dayjs from 'dayjs';

import {
  deviceFileStatusToColor,
  deviceFileStatusToName,
  fetchDeviceFile,
  fetchDeviceFileActions,
  formatDeviceFileSize,
  type screeningservicev1_DeviceFile as DeviceFile,
  type screeningservicev1_DeviceFileAction as DeviceFileAction,
} from '#/api';

import ActionResult from './action-result.vue';

const detail = ref<DeviceFile>();
const activeTab = ref('basic');
// 解析结果懒加载状态：切到该 Tab 才请求（契约 §3.3 大响应警示）
const actions = ref<DeviceFileAction[]>();
const actionsLoading = ref(false);
const actionsError = ref('');

// createdAt/updatedAt 为 RFC3339 UTC，转本地时间展示
function formatUtcTime(value?: string) {
  if (!value) {
    return '-';
  }
  const time = dayjs(value);
  return time.isValid() ? time.format('YYYY-MM-DD HH:mm:ss') : value;
}

// fileModifiedAt 为 ISO8601 +0800 无冒号时区，宽容解析，失败原样展示
function formatLenientTime(value?: string) {
  if (!value) {
    return '-';
  }
  const time = dayjs(value);
  return time.isValid() ? time.format('YYYY-MM-DD HH:mm:ss') : value;
}

// 设备原文透传字段（patientBirthDate 等）原样展示
function displayRaw(value?: number | string) {
  return value === undefined || value === null || value === ''
    ? '-'
    : String(value);
}

const statusName = computed(() => deviceFileStatusToName(detail.value?.status));
const statusColor = computed(() =>
  deviceFileStatusToColor(detail.value?.status),
);

async function loadActions() {
  if (!detail.value?.id || actionsLoading.value) {
    return;
  }
  actionsLoading.value = true;
  actionsError.value = '';
  try {
    const result = await fetchDeviceFileActions(detail.value.id);
    actions.value = result.items ?? [];
  } catch (error: any) {
    actionsError.value =
      error?.message ?? $t('ui.notification.operation_failed');
  } finally {
    actionsLoading.value = false;
  }
}

function handleTabChange() {
  if (activeTab.value === 'actions' && actions.value === undefined) {
    loadActions();
  }
}

const [Drawer, drawerApi] = useVbenDrawer({
  showConfirmButton: false,
  cancelText: $t('ui.button.close'),
  onCancel() {
    drawerApi.close();
  },
  async onOpenChange(isOpen) {
    if (!isOpen) {
      return;
    }
    // 每次打开重置状态，避免串行查看不同文件时残留
    const row = drawerApi.getData<{ row: DeviceFile }>()?.row;
    detail.value = row;
    activeTab.value = 'basic';
    actions.value = undefined;
    actionsLoading.value = false;
    actionsError.value = '';
    if (!row?.id) {
      return;
    }
    // 回查详情获取最新状态（received 解析完成后状态会变化）
    drawerApi.setState({ loading: true });
    try {
      detail.value = await fetchDeviceFile({ id: row.id });
    } catch {
      // 回查失败时保留列表行数据展示
      detail.value = row;
    } finally {
      drawerApi.setState({ loading: false });
    }
  },
});
</script>

<template>
  <Drawer :title="$t('page.deviceFile.detail.title')" class="w-[840px]">
    <a-tabs v-model:active-key="activeTab" @change="handleTabChange">
      <a-tab-pane key="basic" :tab="$t('page.deviceFile.detail.basicTab')">
        <!-- 解析失败原因醒目展示 -->
        <a-alert
          v-if="detail?.status === 'parse_failed' && detail?.parseError"
          :message="$t('page.deviceFile.parseError')"
          :description="detail?.parseError"
          type="error"
          show-icon
          class="mb-3"
        />

        <a-descriptions
          :title="$t('page.deviceFile.detail.fileSection')"
          :column="2"
          size="small"
          bordered
          class="mb-4"
        >
          <a-descriptions-item :label="$t('page.deviceFile.fileName')" :span="2">
            {{ displayRaw(detail?.fileName) }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('page.deviceFile.deviceName')">
            {{ displayRaw(detail?.deviceName) }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('page.deviceFile.fileSize')">
            {{ formatDeviceFileSize(detail?.fileSize) }}
          </a-descriptions-item>
          <a-descriptions-item
            :label="$t('page.deviceFile.fileHash')"
            :span="2"
          >
            <span class="break-all text-xs">
              {{ displayRaw(detail?.fileHash) }}
            </span>
          </a-descriptions-item>
          <a-descriptions-item :label="$t('page.deviceFile.fileModifiedAt')">
            {{ formatLenientTime(detail?.fileModifiedAt) }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('page.deviceFile.receivedAt')">
            {{ formatUtcTime(detail?.createdAt) }}
          </a-descriptions-item>
          <a-descriptions-item
            :label="$t('page.deviceFile.sessionNamespaces')"
            :span="2"
          >
            <span class="break-all text-xs">
              {{ displayRaw(detail?.sessionNamespaces) }}
            </span>
          </a-descriptions-item>
        </a-descriptions>

        <a-descriptions
          :title="$t('page.deviceFile.detail.patientSection')"
          :column="2"
          size="small"
          bordered
          class="mb-4"
        >
          <a-descriptions-item :label="$t('page.deviceFile.patientClientId')">
            {{ displayRaw(detail?.patientClientId) }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('page.deviceFile.patientName')">
            {{ displayRaw(detail?.patientName) }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('page.deviceFile.patientBirthDate')">
            <!-- 设备原文透传，原样宽容展示 -->
            {{ displayRaw(detail?.patientBirthDate) }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('page.deviceFile.patientGender')">
            {{ displayRaw(detail?.patientGender) }}
          </a-descriptions-item>
        </a-descriptions>

        <a-descriptions
          :title="$t('page.deviceFile.detail.parseSection')"
          :column="2"
          size="small"
          bordered
        >
          <a-descriptions-item :label="$t('ui.table.status')">
            <a-tag :color="statusColor">{{ statusName }}</a-tag>
          </a-descriptions-item>
          <a-descriptions-item :label="$t('page.deviceFile.subjectRecordId')">
            {{ detail?.subjectRecordId ? detail.subjectRecordId : '-' }}
          </a-descriptions-item>
          <a-descriptions-item
            :label="$t('ui.table.updatedAt')"
            :span="2"
          >
            {{ formatUtcTime(detail?.updatedAt) }}
          </a-descriptions-item>
        </a-descriptions>
      </a-tab-pane>

      <a-tab-pane key="actions" :tab="$t('page.deviceFile.detail.actionsTab')">
        <a-spin :spinning="actionsLoading">
          <a-alert
            v-if="actionsError"
            :message="actionsError"
            type="error"
            show-icon
            class="mb-3"
          />
          <template v-else-if="actions !== undefined">
            <a-alert
              v-if="actions.length === 0"
              :message="$t('page.deviceFile.detail.noActions')"
              type="info"
              show-icon
            />
            <template v-else>
              <div class="text-muted-foreground mb-2 text-xs">
                {{
                  $t('page.deviceFile.detail.actionCount', {
                    count: actions.length,
                  })
                }}
              </div>
              <ActionResult
                v-for="action in actions"
                :key="action.id"
                :action="action"
              />
            </template>
          </template>
          <!-- 加载中的占位高度，避免 spin 塌缩 -->
          <div v-if="actionsLoading" class="h-40" />
        </a-spin>
      </a-tab-pane>
    </a-tabs>
  </Drawer>
</template>
