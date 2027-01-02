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
  // 没有名称也会留出名称那一列，去掉才能居中。
  commonConfig: { hideLabel: true },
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
  <!-- 整块区域都能放下文件，按钮也能点开选择。 -->
  <div
    class="sheet-upload"
    :inert="disabled"
    @dragover.prevent
    @drop.prevent="choose($event.dataTransfer?.files[0])"
  >
    <UploadForm class="sheet-upload-form" />
    <p>{{ t('limit') }}</p>
  </div>
</template>
<style scoped>
/* 虚线框表示可以把文件拖进来 */
.sheet-upload {
  padding: var(--os-s5) var(--os-s4);
  text-align: center;
  background: var(--os-sunken);
  border: var(--os-bw) dashed var(--os-line-control);
  border-radius: var(--os-r-md);
}

.sheet-upload-form {
  display: flex;
  justify-content: center;
}

/* 格式和大小限制写在按钮下面 */
.sheet-upload p {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

/* 按钮由表单控件生成，手机上加高。 */
.sheet-upload :deep(.ant-btn) {
  @media (width <= 760px) {
    min-height: var(--os-ctl);
  }
}
</style>
