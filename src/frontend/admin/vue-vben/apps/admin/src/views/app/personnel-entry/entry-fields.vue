<script setup lang="ts">
// 分区表单使用 Vben 注册组件，必填校验仅在正式办理时触发。
import type { VbenFormSchema } from '#/adapter/form';

import { watch } from 'vue';

import { useVbenForm } from '#/adapter/form';

const props = defineProps<{
  schema: VbenFormSchema[]; // 获权字段
  singleColumn?: boolean; // 狭窄的办理弹窗始终单列
  values: Record<string, unknown>; // 父页面持有的本次输入
}>();
const emit = defineEmits<{ change: [values: Record<string, unknown>] }>();
const [Form, form] = useVbenForm({
  commonConfig: { labelWidth: 132, componentProps: { class: 'w-full' } },
  wrapperClass: props.singleColumn
    ? 'grid-cols-1'
    : 'grid-cols-1 gap-x-6 md:grid-cols-2 xl:grid-cols-3',
  schema: props.schema,
  showDefaultActions: false,
  // 新增字段、联动清空只由持有该字段的分区同步。
  handleValuesChange: sync,
});

// 只通知本分区实际修改过的字段。
function sync(values: Record<string, unknown>) {
  const changes = props.schema.filter(
    ({ fieldName }) =>
      Object.hasOwn(values, fieldName) &&
      !Object.is(props.values[fieldName], values[fieldName]),
  );
  if (changes.length > 0)
    emit(
      'change',
      Object.fromEntries(
        changes.map(({ fieldName }) => [fieldName, values[fieldName]]),
      ),
    );
}

// 防抖结束前立即点保存或确认也要读取最后一次输入。
async function flush() {
  sync(await form.getValues());
}
// 候选变化只替换字段定义，不销毁用户输入。
watch(
  () => props.schema,
  (schema) => form.setState({ schema }),
);
// 只覆盖外部真正改动的值，其他分区刷新候选不触碰焦点所在的输入。
let last: Record<string, unknown> = {};
watch(
  () => [props.values, props.schema],
  () => {
    const entries = props.schema.map(({ fieldName }) => [
      fieldName,
      props.values[fieldName],
    ]);
    const changed = entries.filter(
      ([key, value]) =>
        typeof key === 'string' &&
        (!Object.hasOwn(last, key) || last[key] !== value),
    );
    last = Object.fromEntries(entries);
    if (changed.length > 0)
      void form.setValues(Object.fromEntries(changed), false);
  },
  { immediate: true, flush: 'post' },
);
defineExpose({
  flush,
  async validate() {
    await flush();
    return form.validate();
  },
});
</script>

<template>
  <Form class="entry-fields" />
</template>

<style scoped>
/* 手机放不下左名称右输入，名称改到输入上面，靠左对齐。 */
.entry-fields :deep(.flex-row.items-center:has(> label)) {
  @media (width <= 760px) {
    flex-direction: column;
    gap: var(--os-s1);
    align-items: stretch;
  }
}

/* 名称宽度由表单写在行内，只能在这里盖过去。 */
.entry-fields :deep(.flex-row.items-center > label) {
  @media (width <= 760px) {
    justify-content: flex-start;
    width: auto !important;
  }
}
</style>
