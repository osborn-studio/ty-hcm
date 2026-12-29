<script setup lang="ts">
// 工作簿交给业务层读取，绝不触发组件默认上传。
import { h, resolveComponent } from 'vue';

import { useVbenForm } from '#/adapter/form';

import { t } from './labels';

const props = defineProps<{ disabled?: boolean }>();
const emit = defineEmits<{ file: [value: File] }>();
const button = resolveComponent('a-button'); // 使用已注册控件

// 拖放与点选共用一次验证。
function choose(file?: File) {
  if (file && !props.disabled) emit('file', file);
  return false;
}
const [UploadForm] = useVbenForm({
  showDefaultActions: false,
  wrapperClass: 'grid-cols-1',
  schema: [
    {
      component: 'Upload',
      fieldName: 'book',
      label: '',
      componentProps: {
        accept: '.xlsx',
        beforeUpload: choose,
        showUploadList: false,
        fileList: [],
        multiple: false,
      },
      // 不显示原文件名。
      renderComponentContent: () => ({
        default: () => h(button, { disabled: props.disabled }, () => t('drop')),
      }),
    },
  ],
});
</script>
<template>
  <div
    class="bg-muted/30 rounded-md border border-dashed p-7 text-center"
    :inert="disabled"
    @dragover.prevent
    @drop.prevent="choose($event.dataTransfer?.files[0])"
  >
    <UploadForm class="flex justify-center" />
    <span class="text-muted-foreground text-sm">{{ t('limit') }}</span>
  </div>
</template>
