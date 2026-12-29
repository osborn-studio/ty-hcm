<script setup lang="ts">
// 只传材料序号和业务回执，禁止框架自动提交或显示原文件名。
import type { MaterialPart } from '../../../../api';

import { h, onScopeDispose, ref, resolveComponent, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

// 上传只走注册表单和业务层。
import { useVbenForm } from '../../../../adapter/form';
import {
  materialUpload,
  onPersonnelClear,
  personnelMessage,
} from '../../../../api';

const props = defineProps<{
  imagesOnly?: boolean; // 原件仅接收照片
  label: string; // 资料名与序号
  send: (part: MaterialPart) => Promise<unknown>; // 当前办理人、资料和版本已绑定
}>();
const emit = defineEmits<{ uploaded: [receipt: unknown] }>(); // 归单成功回执
const current = shallowRef<ReturnType<typeof materialUpload>>(); // 当前文件
const busy = ref(false);
const button = resolveComponent('a-button');

// 取消、卸载与清场都释放文件。
function clear() {
  current.value?.cancel();
  current.value = undefined;
  busy.value = false;
}
onPersonnelClear(clear);
onScopeDispose(clear);

// 仅中断时提供继续上传，本地格式错误须重新选择。
async function resume() {
  const task = current.value;
  if (!task || busy.value) return;
  busy.value = true;
  try {
    const receipt = await task.resume();
    if (task !== current.value) return;
    clear();
    emit('uploaded', receipt);
  } catch (error) {
    if (task !== current.value) return; // 已取消的上传不影响新文件
    busy.value = false;
    const code =
      error instanceof Error ? Reflect.get(error, 'code') : undefined;
    if (code === 400 || code === 413) clear();
    const message =
      code === 400 ? $t('personnel.format') : personnelMessage(error);
    if (message) notification.error({ message });
  }
}

// 替换文件即创建新的传输，表单不接管内容。
function beforeUpload(file: File) {
  if (!busy.value) {
    clear();
    current.value = materialUpload(file, props.send, props.imagesOnly);
    void resume();
  }
  return false;
}

// 注册名绑定受控文件列表，禁止上传控件留存旧文件。
const [Form] = useVbenForm({
  showDefaultActions: false,
  wrapperClass: 'grid-cols-1',
  schema: [
    {
      component: 'Upload',
      fieldName: 'material',
      label: props.label,
      // 不让控件持有原文件或另发网络请求。
      componentProps: {
        accept: props.imagesOnly ? '.png,.jpg,.jpeg' : '.png,.jpg,.jpeg,.pdf',
        beforeUpload,
        fileList: [],
        showUploadList: false,
        multiple: false,
      },
      // 控件只显示材料名称。
      renderComponentContent: () => ({
        default: () =>
          h(button, { loading: busy.value }, () => $t('personnel.upload')),
      }),
    },
  ],
});
</script>

<template>
  <div class="flex flex-wrap items-start gap-2">
    <Form />
    <a-button v-if="current && !busy" type="link" @click="resume">
      {{ $t('personnel.resume') }}
    </a-button>
    <a-button v-if="current" type="link" @click="clear">
      {{ $t('personnel.cancel') }}
    </a-button>
  </div>
</template>
