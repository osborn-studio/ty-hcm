<script lang="ts" setup>
import { ref } from 'vue';
import { useVbenModal } from '@vben/common-ui';
import { notification } from 'ant-design-vue';
import { fetchActivityQrCode, useRefreshActivityQrCode } from '#/api';

const qrData = ref<any>(null);
const activityId = ref<number>(0);

const { mutateAsync: refreshQrCode } = useRefreshActivityQrCode();

const [Modal, modalApi] = useVbenModal({
  onOpenChange(isOpen: boolean) {
    if (!isOpen) return;
    const data = modalApi.getData<{ id: number }>();
    activityId.value = data?.id ?? 0;
    loadQrCode();
  },
});

async function loadQrCode() {
  try {
    // 命令式拉取（useGetActivityQrCode 是 useQuery hook，只能在 setup 内用）
    const result = await fetchActivityQrCode({ id: activityId.value });
    qrData.value = result;
  } catch (e) {
    notification.error({ message: (e as any)?.message || '加载二维码失败' });
  }
}

async function handleRefresh() {
  try {
    const result = await refreshQrCode({ id: activityId.value });
    qrData.value = result;
    notification.success({ message: '验证码已刷新' });
  } catch (e) {
    notification.error({ message: (e as any)?.message || '刷新失败' });
  }
}
</script>

<template>
  <Modal title="活动二维码" class="w-[480px]">
    <div v-if="qrData" class="flex flex-col items-center gap-4 py-4">
      <img :src="qrData.qrImageUrl" alt="活动二维码" class="w-[320px] h-[320px] object-contain border rounded" v-if="qrData.qrImageUrl" />
      <a-empty v-else description="二维码图片未生成" />
      <div class="text-center">
        <div class="text-lg font-bold tracking-widest">{{ qrData.verifyCode || '（无验证码）' }}</div>
        <div class="text-gray-400 text-xs mt-1">最近刷新：{{ qrData.qrRefreshedAt ? new Date(qrData.qrRefreshedAt).toLocaleString() : '—' }} {{ qrData.qrRefreshedByName ? '· ' + qrData.qrRefreshedByName : '' }}</div>
      </div>
      <a-popconfirm title="刷新后已分发的旧二维码将立即失效，需重新更换物料。确认刷新？" @confirm="handleRefresh">
        <a-button type="primary" danger>刷新验证码</a-button>
      </a-popconfirm>
    </div>
    <a-empty v-else description="加载中..." />
  </Modal>
</template>
