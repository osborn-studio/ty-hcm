<script setup lang="ts">
// 分区表单使用 Vben 注册组件，必填校验仅在正式办理时触发。
import type { VbenFormSchema } from '#/adapter/form';

import { watch } from 'vue';

import { useVbenForm } from '#/adapter/form';

const props = defineProps<{
  schema: VbenFormSchema[]; // 获权字段
  values: Record<string, unknown>; // 父页面持有的本次输入
}>();
const emit = defineEmits<{ change: [values: Record<string, unknown>] }>();
const [Form, form] = useVbenForm({
  commonConfig: { labelWidth: 132, componentProps: { class: 'w-full' } },
  wrapperClass: 'grid-cols-1 gap-x-6 md:grid-cols-2 xl:grid-cols-3',
  schema: props.schema,
  showDefaultActions: false,
  // 新增字段、联动清空只由持有该字段的分区同步。
  handleValuesChange(values) {
    const changes = props.schema.filter(
      ({ fieldName }) =>
        Object.hasOwn(values, fieldName) && !Object.is(props.values[fieldName], values[fieldName]),
    );
    if (changes.length)
      emit('change', Object.fromEntries(changes.map(({ fieldName }) => [fieldName, values[fieldName]])));
  },
});
// 候选变化只替换字段定义，不销毁用户输入。
watch(
  () => props.schema,
  (schema) => form.setState({ schema }),
);
// 同步回读和联动清除的字段。
watch(
  () => [props.values, props.schema],
  () => {
    const entries = props.schema.map(({ fieldName }) => [fieldName, props.values[fieldName]]);
    void form.setValues(Object.fromEntries(entries), false);
  },
  { immediate: true, flush: 'post' },
);
defineExpose({ validate: () => form.validate() });
</script>

<template>
  <Form />
</template>
