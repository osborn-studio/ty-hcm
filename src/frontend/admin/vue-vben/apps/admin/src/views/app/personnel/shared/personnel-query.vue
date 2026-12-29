<script setup lang="ts">
// 三列查询区，重置后按表单默认值重新查询。
import type { VbenFormSchema } from '../../../../adapter/form';

import { $t } from '@vben/locales';

import { useVbenForm } from '../../../../adapter/form';

const props = defineProps<{ schema: VbenFormSchema[] }>(); // 使用已注册的表单字段
const emit = defineEmits<{ search: [values: Record<string, unknown>] }>(); // 对外只发送查询值

// 保留页面提供的日期和其他默认值。
async function reset() {
  await api.resetForm();
  emit('search', await api.getValues());
}

const [Form, api] = useVbenForm({
  schema: props.schema,
  commonConfig: {
    labelWidth: 100,
    componentProps: { class: 'w-full' },
    formItemClass: 'mb-0',
  },
  wrapperClass: 'grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3',
  actionWrapperClass: 'col-end-[-1] justify-end',
  // 操作靠右，回车与搜索按钮走相同提交。
  showCollapseButton: false,
  collapsed: false,
  submitOnEnter: true,
  handleReset: reset,
  handleSubmit: (values) => emit('search', values),
  resetButtonOptions: { content: $t('personnel.reset') },
  submitButtonOptions: { content: $t('personnel.search') },
});
defineExpose({ api });
</script>

<template>
  <section class="bg-card shrink-0 rounded-md p-4"><Form /></section>
</template>
