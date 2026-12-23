<!--
  FOL 回访抽屉（任务 0006）
  FOL-03/04/05：意愿选择 + 预约门店候选 + 预约时间/时间段 + 核销码生成
-->
<script lang="ts" setup>
import { ref } from 'vue';
import { useVbenDrawer } from '@vben/common-ui';
import { notification } from 'ant-design-vue';
import dayjs from 'dayjs';
import {
  fetchFollowup,
  fetchListCandidateStores,
  useVisitFollowup,
} from '#/api';

const subjectRecordId = ref(0);
const version = ref(0);
const loading = ref(false);
const storesLoading = ref(false);

// 表单状态
const willingToVisit = ref<'WILLING_VISIT' | 'UNWILLING_VISIT'>('WILLING_VISIT');
const storeOptions = ref<{ label: string; value: number }[]>([]);
const selectedStore = ref<number | undefined>();
const appointmentDate = ref<string | undefined>();
const appointmentSlot = ref<string | undefined>();

const slotOptions = [
  { label: '上午', value: 'MORNING' },
  { label: '下午', value: 'AFTERNOON' },
  { label: '晚上', value: 'EVENING' },
];

const { mutateAsync: visitFollowup } = useVisitFollowup();

const [Drawer, drawerApi] = useVbenDrawer({
  onConfirm() {
    handleSubmit();
  },
  onOpenChange(isOpen) {
    if (!isOpen) {
      resetForm();
      return;
    }
    const data = drawerApi.getData<{ subjectRecordId: number; version: number }>();
    if (data?.subjectRecordId) {
      subjectRecordId.value = data.subjectRecordId;
      loadDetailAndStores(data.subjectRecordId);
    }
  },
});

// 加载详情（取 version + activityId）+ 候选门店
async function loadDetailAndStores(id: number) {
  loading.value = true;
  try {
    const detail = await fetchFollowup({ subjectRecordId: id });
    version.value = detail?.journey?.version ?? 0;
    // 候选门店（需要 activityId）
    const activityId = detail?.journey?.activityId ?? 0;
    if (activityId > 0) {
      await loadStores(activityId);
    }
  } catch {
    // 加载失败不阻塞（version 从父组件传入的 0 兜底）
  } finally {
    loading.value = false;
  }
}

// 加载候选门店
async function loadStores(activityId: number) {
  storesLoading.value = true;
  try {
    const resp = await fetchListCandidateStores({ activityId });
    storeOptions.value = (resp?.items ?? []).map((s) => ({
      label: `${s.name ?? ''}（${s.address ?? ''}）`,
      value: s.id ?? 0,
    }));
  } catch {
    storeOptions.value = [];
  } finally {
    storesLoading.value = false;
  }
}

// 提交回访（原子事务）
async function handleSubmit() {
  // 愿意时校验预约字段
  if (willingToVisit.value === 'WILLING_VISIT') {
    if (!selectedStore.value || !appointmentDate.value || !appointmentSlot.value) {
      notification.warning({ message: '请填写预约门店、日期和时间段' });
      return;
    }
  }
  loading.value = true;
  try {
    const resp = await visitFollowup({
      subjectRecordId: subjectRecordId.value,
      willingToVisit: willingToVisit.value as any,
      appointedStoreId: willingToVisit.value === 'WILLING_VISIT' ? selectedStore.value : undefined,
      // RFC3339 字符串（protojson 要求）：取所选日期 UTC 零点，后端落库再截断到日期（时间段由 slot 承载）
      appointmentTime: willingToVisit.value === 'WILLING_VISIT' && appointmentDate.value
        ? dayjs(appointmentDate.value).format('YYYY-MM-DD[T00:00:00Z]')
        : undefined,
      appointmentSlot: willingToVisit.value === 'WILLING_VISIT' ? appointmentSlot.value : undefined,
      version: version.value,
    } as any);
    // 成功提示
    if (resp?.verifyCodeGenerated) {
      notification.success({ message: '回访成功', description: '核销码已生成，可在详情中查看' });
    } else {
      notification.success({ message: '回访成功', description: '已记录不愿到店' });
    }
    drawerApi.close();
  } catch (e) {
    notification.error({ message: (e as any)?.message || '回访失败' });
  } finally {
    loading.value = false;
  }
}

function resetForm() {
  subjectRecordId.value = 0;
  version.value = 0;
  willingToVisit.value = 'WILLING_VISIT';
  selectedStore.value = undefined;
  appointmentDate.value = undefined;
  appointmentSlot.value = undefined;
  storeOptions.value = [];
}
</script>

<template>
  <Drawer title="执行回访" class="w-[560px]" :loading="loading" confirm-text="提交回访" show-footer>
    <div class="p-4 space-y-6">
      <!-- 意愿选择 -->
      <div>
        <label class="mb-2 block font-medium">回访意愿</label>
        <a-radio-group v-model:value="willingToVisit">
          <a-radio value="WILLING_VISIT">愿意到店</a-radio>
          <a-radio value="UNWILLING_VISIT">不愿意到店</a-radio>
        </a-radio-group>
      </div>

      <!-- 预约信息（仅愿意时显示） -->
      <template v-if="willingToVisit === 'WILLING_VISIT'">
        <a-divider>预约信息</a-divider>
        <div class="space-y-4">
          <!-- 预约门店 -->
          <div>
            <label class="mb-2 block font-medium">预约门店</label>
            <a-select
              v-model:value="selectedStore"
              :options="storeOptions"
              :loading="storesLoading"
              placeholder="选择协办门店"
              show-search
              allow-clear
            />
          </div>
          <!-- 预约日期 -->
          <div>
            <label class="mb-2 block font-medium">预约日期</label>
            <a-date-picker
              v-model:value="appointmentDate"
              style="width: 100%"
              placeholder="选择日期"
            />
          </div>
          <!-- 预约时间段 -->
          <div>
            <label class="mb-2 block font-medium">时间段</label>
            <a-select
              v-model:value="appointmentSlot"
              :options="slotOptions"
              placeholder="选择时间段"
              allow-clear
            />
          </div>
        </div>
      </template>

      <!-- 不愿意提示 -->
      <div v-else class="rounded bg-gray-50 p-3 text-sm text-gray-500">
        确认后该受试者旅程将结束（结束原因：不愿到店）
      </div>
    </div>
  </Drawer>
</template>
