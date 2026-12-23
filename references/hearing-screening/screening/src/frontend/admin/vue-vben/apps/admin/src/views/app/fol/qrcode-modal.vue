<!--
  FOL 核销码弹窗（任务 0008）
  FOL-R06/R09：分态响应（NONE/ACTIVE/INACTIVE/VERIFIED）+ 图片展示 + regenerateImage
-->
<script lang="ts" setup>
import type { VerifyCode } from '#/api';

import { ref, computed } from 'vue';
import { useVbenModal } from '@vben/common-ui';
import { notification } from 'ant-design-vue';
import { fetchVerifyCode } from '#/api';

const verifyCode = ref<VerifyCode | null>(null);
const loading = ref(false);
const subjectRecordId = ref(0);

// 状态分态文案
const statusText = computed(() => {
  switch (verifyCode.value?.verifyCodeStatus) {
    case 'NONE': return '待预约';
    case 'ACTIVE': return '有效';
    case 'INACTIVE': return '预约已取消';
    case 'VERIFIED': return '已核销';
    default: return '-';
  }
});

const statusColor = computed(() => {
  switch (verifyCode.value?.verifyCodeStatus) {
    case 'ACTIVE': return 'green';
    case 'INACTIVE': return 'orange';
    case 'VERIFIED': return 'blue';
    default: return 'default';
  }
});

// 是否展示明文（NONE/VERIFIED 不返）
const showCode = computed(() => {
  return verifyCode.value?.verifyCodeStatus === 'ACTIVE' || verifyCode.value?.verifyCodeStatus === 'INACTIVE';
});

const [Modal, modalApi] = useVbenModal({
  onOpenChange(isOpen) {
    if (!isOpen) {
      verifyCode.value = null;
      subjectRecordId.value = 0;
      return;
    }
    const data = modalApi.getData<{ subjectRecordId: number }>();
    if (data?.subjectRecordId) {
      subjectRecordId.value = data.subjectRecordId;
      loadVerifyCode(data.subjectRecordId);
    }
  },
});

// 加载核销码
async function loadVerifyCode(id: number) {
  loading.value = true;
  try {
    verifyCode.value = await fetchVerifyCode({ subjectRecordId: id });
  } catch {
    verifyCode.value = null;
  } finally {
    loading.value = false;
  }
}

// 重新生成二维码图片
async function handleRegenerate() {
  loading.value = true;
  try {
    verifyCode.value = await fetchVerifyCode({ subjectRecordId: subjectRecordId.value, regenerateImage: true });
    notification.success({ message: '已触发重新生成', description: '图片稍后刷新' });
  } catch (e) {
    notification.error({ message: (e as any)?.message || '重新生成失败' });
  } finally {
    loading.value = false;
  }
}
</script>

<template>
  <Modal title="核销码" class="w-[420px]">
    <div class="flex flex-col items-center justify-center space-y-4 py-6">
      <!-- 加载中 -->
      <a-spin v-if="loading" />

      <template v-else-if="verifyCode">
        <!-- 状态标签 -->
        <a-tag :color="statusColor" class="text-base px-4 py-1">
          {{ statusText }}
        </a-tag>

        <!-- 明文核销码（ACTIVE/INACTIVE） -->
        <div v-if="showCode && verifyCode.verifyCode" class="text-center">
          <div class="text-xs text-gray-400 mb-1">核销码</div>
          <div class="text-3xl font-bold tracking-[0.3em] text-gray-800">
            {{ verifyCode.verifyCode }}
          </div>
        </div>

        <!-- NONE 提示 -->
        <div v-if="verifyCode.verifyCodeStatus === 'NONE'" class="text-gray-400">
          该受试者尚未预约，核销码待生成
        </div>

        <!-- VERIFIED 提示（防重放，不返明文） -->
        <div v-if="verifyCode.verifyCodeStatus === 'VERIFIED'" class="text-gray-400">
          核销码已核销，不可再次使用
        </div>

        <!-- 二维码图片 -->
        <div v-if="verifyCode.verifyQrImageUrl" class="border rounded-lg p-2">
          <img :src="verifyCode.verifyQrImageUrl" alt="核销码二维码" class="w-48 h-48 object-contain" />
        </div>
        <div v-else-if="showCode" class="text-center text-xs text-gray-400">
          <div class="mb-2">⏳ 二维码图片生成中…</div>
          <a-button size="small" @click="handleRegenerate">重新生成图片</a-button>
        </div>
      </template>

      <a-empty v-else description="加载失败" />
    </div>
  </Modal>
</template>
