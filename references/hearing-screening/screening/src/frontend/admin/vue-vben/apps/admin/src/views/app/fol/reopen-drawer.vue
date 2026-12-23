<!--
  FOL 重开抽屉（任务 0007）
  FOL-R15：ENDED→PENDING_FOLLOWUP/APPOINTED，含改意愿 restoreTo
-->
<script lang="ts" setup>
import { ref } from 'vue';
import { useVbenDrawer } from '@vben/common-ui';
import { notification } from 'ant-design-vue';
import { fetchFollowup, useReopenFollowup } from '#/api';

const subjectRecordId = ref(0);
const version = ref(0);
const loading = ref(false);

const reopenReason = ref('');
const restoreTo = ref<string | undefined>(undefined);

const restoreOptions = [
  { label: '恢复至待回访（改意愿）', value: 'RESTORE_PENDING_FOLLOWUP' },
  { label: '恢复至已预约（复用核销码）', value: 'RESTORE_APPOINTED' },
];

const { mutateAsync: reopen } = useReopenFollowup();

const [Drawer, drawerApi] = useVbenDrawer({
  onConfirm() { handleSubmit(); },
  onOpenChange(isOpen) {
    if (!isOpen) { resetForm(); return; }
    const data = drawerApi.getData<{ subjectRecordId: number; version: number }>();
    if (data?.subjectRecordId) {
      subjectRecordId.value = data.subjectRecordId;
      loadVersion(data.subjectRecordId);
    }
  },
});

async function loadVersion(id: number) {
  try {
    const detail = await fetchFollowup({ subjectRecordId: id });
    version.value = detail?.journey?.version ?? 0;
  } catch { /* ignore */ }
}

async function handleSubmit() {
  if (!reopenReason.value.trim()) {
    notification.warning({ message: '请填写重新打开原因' });
    return;
  }
  loading.value = true;
  try {
    await reopen({
      subjectRecordId: subjectRecordId.value,
      reopenReason: reopenReason.value,
      restoreTo: restoreTo.value ? (restoreTo.value as any) : undefined,
      version: version.value,
    } as any);
    notification.success({ message: '已重新打开' });
    drawerApi.close();
  } catch (e) {
    notification.error({ message: (e as any)?.message || '重开失败' });
  } finally { loading.value = false; }
}

function resetForm() {
  subjectRecordId.value = 0; version.value = 0;
  reopenReason.value = ''; restoreTo.value = undefined;
}
</script>

<template>
  <Drawer title="重新打开" class="w-[480px]" :loading="loading" confirm-text="确认重开" show-footer>
    <div class="p-4 space-y-4">
      <div>
        <label class="mb-2 block font-medium">重新打开原因 <span class="text-red-500">*</span></label>
        <a-textarea v-model:value="reopenReason" :rows="3" placeholder="请输入重新打开原因（≤200字）" :maxlength="200" show-count />
      </div>
      <div>
        <label class="mb-2 block font-medium">恢复至状态（可选）</label>
        <a-select v-model:value="restoreTo" :options="restoreOptions" placeholder="不选则系统自动回溯" allow-clear />
        <div class="mt-1 text-xs text-gray-400">改意愿场景选"恢复至待回访"；不选则按回访历史自动定位</div>
      </div>
    </div>
  </Drawer>
</template>
