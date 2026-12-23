<!--
  FOL 终止抽屉（任务 0007）
  FOL-R14：APPOINTED→ENDED+TERMINATED，核销码失效
-->
<script lang="ts" setup>
import { ref, computed } from 'vue';
import { useVbenDrawer } from '@vben/common-ui';
import { notification } from 'ant-design-vue';
import { fetchFollowup, useTerminateFollowup } from '#/api';

const subjectRecordId = ref(0);
const version = ref(0);
const loading = ref(false);

const terminateReason = ref<string | undefined>();
const remark = ref('');

const reasonOptions = [
  { label: '爽约', value: 'NO_SHOW' },
  { label: '联系不上', value: 'UNREACHABLE' },
  { label: '自愿放弃', value: 'GIVE_UP' },
  { label: '其他', value: 'OTHER' },
];

const isOther = computed(() => terminateReason.value === 'OTHER');
const { mutateAsync: terminate } = useTerminateFollowup();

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
  if (!terminateReason.value) {
    notification.warning({ message: '请选择终止原因' });
    return;
  }
  if (isOther.value && !remark.value.trim()) {
    notification.warning({ message: '终止原因为"其他"时备注必填' });
    return;
  }
  loading.value = true;
  try {
    await terminate({
      subjectRecordId: subjectRecordId.value,
      terminateReason: terminateReason.value as any,
      remark: remark.value || undefined,
      version: version.value,
    } as any);
    notification.success({ message: '已终止跟进' });
    drawerApi.close();
  } catch (e) {
    notification.error({ message: (e as any)?.message || '终止失败' });
  } finally { loading.value = false; }
}

function resetForm() {
  subjectRecordId.value = 0; version.value = 0;
  terminateReason.value = undefined; remark.value = '';
}
</script>

<template>
  <Drawer title="终止跟进" class="w-[480px]" :loading="loading" confirm-text="确认终止" show-footer>
    <div class="p-4 space-y-4">
      <div class="rounded bg-orange-50 p-3 text-sm text-orange-600">
        ⓘ 终止后核销码将失效，旅程状态变为"已结束"。如需恢复请使用"重新打开"。
      </div>
      <div>
        <label class="mb-2 block font-medium">终止原因 <span class="text-red-500">*</span></label>
        <a-select v-model:value="terminateReason" :options="reasonOptions" placeholder="选择终止原因" />
      </div>
      <div v-if="isOther">
        <label class="mb-2 block font-medium">备注 <span class="text-red-500">*</span></label>
        <a-textarea v-model:value="remark" :rows="3" placeholder="请输入终止原因说明（≤200字）" :maxlength="200" show-count />
      </div>
    </div>
  </Drawer>
</template>
