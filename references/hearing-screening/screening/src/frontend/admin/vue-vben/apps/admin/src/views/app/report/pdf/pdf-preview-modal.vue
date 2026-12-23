<script lang="ts" setup>
import { ref } from 'vue';

import { useVbenModal } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { fetchReportPdfBlob } from '#/api';

// PDF 预览弹窗(计划 529525 任务 0005,PRD RPT-R24/契约 §2.5):
// blob 经既有下载通道拉取(JWT 随头,禁裸链),URL.createObjectURL + iframe 内嵌;
// 拉取失败/浏览器不支持内嵌时降级提示"下载查看"。

// 预览对象地址与状态(failed=降级提示;failReason 透出后端文案,补齐 GAP-2)
const objectUrl = ref('');
const failed = ref(false);
const failReason = ref('');
const title = ref('');

// 打开时拉取 blob;关闭时释放对象地址防内存泄漏
const [Modal, modalApi] = useVbenModal({
  footer: false,
  async onOpenChange(isOpen) {
    if (isOpen) {
      const data = modalApi.getData<{ fileName: string; reportId: number }>();
      title.value = data?.fileName ?? '';
      failed.value = false;
      failReason.value = '';
      modalApi.setState({ loading: true });
      try {
        const blob = await fetchReportPdfBlob(data?.reportId ?? 0);
        objectUrl.value = URL.createObjectURL(
          // 显式标注 MIME,保证浏览器内置 viewer 内嵌渲染
          new Blob([blob], { type: 'application/pdf' }),
        );
      } catch (error: any) {
        failed.value = true;
        // 后端具体文案(如"报告文件缺失，请重新生成")附于降级提示
        failReason.value = error?.message ?? '';
      } finally {
        modalApi.setState({ loading: false });
      }
    } else if (objectUrl.value) {
      URL.revokeObjectURL(objectUrl.value);
      objectUrl.value = '';
    }
  },
});
</script>

<template>
  <Modal :title="title" class="h-[80vh] w-[860px]">
    <!-- 拉取失败:降级提示下载查看,附后端具体文案(PRD §9 兼容口径/GAP-2) -->
    <a-alert
      v-if="failed"
      :description="failReason || undefined"
      :message="$t('page.report.text.previewFallback')"
      show-icon
      type="warning"
    />
    <!-- 内嵌预览:iframe 承载浏览器内置 PDF viewer -->
    <iframe
      v-else-if="objectUrl"
      :src="objectUrl"
      class="h-[70vh] w-full border-0"
      :title="title"
    ></iframe>
  </Modal>
</template>
