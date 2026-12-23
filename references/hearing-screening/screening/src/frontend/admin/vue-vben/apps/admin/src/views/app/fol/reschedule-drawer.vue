<!--
  FOL 改期抽屉（任务 0007）
  FOL-R12：APPOINTED→APPOINTED，updateMask，核销码不变
-->
<script lang="ts" setup>
import { ref } from 'vue';
import { useVbenDrawer } from '@vben/common-ui';
import { notification } from 'ant-design-vue';
import dayjs from 'dayjs';
import { fetchFollowup, fetchListCandidateStores, useRescheduleFollowup } from '#/api';

const subjectRecordId = ref(0);
const version = ref(0);
const loading = ref(false);

const storeOptions = ref<{ label: string; value: number }[]>([]);
const selectedStore = ref<number | undefined>();
const appointmentDate = ref<string | undefined>();
const appointmentSlot = ref<string | undefined>();

const slotOptions = [
  { label: '上午', value: 'MORNING' },
  { label: '下午', value: 'AFTERNOON' },
  { label: '晚上', value: 'EVENING' },
];

const { mutateAsync: reschedule } = useRescheduleFollowup();

const [Drawer, drawerApi] = useVbenDrawer({
  onConfirm() { handleSubmit(); },
  onOpenChange(isOpen) {
    if (!isOpen) { resetForm(); return; }
    const data = drawerApi.getData<{ subjectRecordId: number; version: number }>();
    if (data?.subjectRecordId) {
      subjectRecordId.value = data.subjectRecordId;
      loadDetail(data.subjectRecordId);
    }
  },
});

async function loadDetail(id: number) {
  loading.value = true;
  try {
    const detail = await fetchFollowup({ subjectRecordId: id });
    version.value = detail?.journey?.version ?? 0;
    // 预填当前预约值
    selectedStore.value = detail?.journey?.appointedStoreId ?? undefined;
    appointmentSlot.value = detail?.journey?.appointmentSlot ?? undefined;
    // 候选门店
    const activityId = detail?.journey?.activityId ?? 0;
    if (activityId > 0) await loadStores(activityId);
  } catch { /* ignore */ } finally { loading.value = false; }
}

async function loadStores(activityId: number) {
  try {
    const resp = await fetchListCandidateStores({ activityId });
    storeOptions.value = (resp?.items ?? []).map((s) => ({
      label: `${s.name ?? ''}（${s.address ?? ''}）`, value: s.id ?? 0,
    }));
  } catch { storeOptions.value = []; }
}

async function handleSubmit() {
  if (!selectedStore.value || !appointmentDate.value || !appointmentSlot.value) {
    notification.warning({ message: '请填写完整的预约门店、日期和时间段' });
    return;
  }
  loading.value = true;
  try {
    await reschedule({
      subjectRecordId: subjectRecordId.value,
      appointedStoreId: selectedStore.value,
      // RFC3339 字符串（protojson 要求）：取所选日期 UTC 零点，后端落库再截断到日期（时间段由 slot 承载）
      appointmentTime: dayjs(appointmentDate.value).format('YYYY-MM-DD[T00:00:00Z]'),
      appointmentSlot: appointmentSlot.value,
      // FieldMask protojson 形式 = 逗号分隔 camelCase 字符串（非 {paths:[]} 对象）；Reschedule mask 仅这三项（不含 id）
      updateMask: 'appointedStoreId,appointmentTime,appointmentSlot',
      version: version.value,
    } as any);
    notification.success({ message: '改期成功' });
    drawerApi.close();
  } catch (e) {
    notification.error({ message: (e as any)?.message || '改期失败' });
  } finally { loading.value = false; }
}

function resetForm() {
  subjectRecordId.value = 0; version.value = 0;
  selectedStore.value = undefined; appointmentDate.value = undefined; appointmentSlot.value = undefined;
  storeOptions.value = [];
}
</script>

<template>
  <Drawer title="改期" class="w-[500px]" :loading="loading" confirm-text="确认改期" show-footer>
    <div class="p-4 space-y-4">
      <div>
        <label class="mb-2 block font-medium">预约门店</label>
        <a-select v-model:value="selectedStore" :options="storeOptions" placeholder="选择门店" show-search allow-clear />
      </div>
      <div>
        <label class="mb-2 block font-medium">预约日期</label>
        <a-date-picker v-model:value="appointmentDate" style="width: 100%" placeholder="选择日期" />
      </div>
      <div>
        <label class="mb-2 block font-medium">时间段</label>
        <a-select v-model:value="appointmentSlot" :options="slotOptions" placeholder="选择时间段" allow-clear />
      </div>
    </div>
  </Drawer>
</template>
