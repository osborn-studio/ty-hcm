<script setup lang="ts">
// 清单筛选：常用条件一直露出，其余收进「更多条件」。收起时写明还有几个在用。
import type { VbenFormSchema } from '#/adapter/form';

import { computed, ref } from 'vue';

import { $t } from '@vben/locales';

import { Button } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { OsIcon } from '#/components/os';

import { say } from './text';

const props = defineProps<{
  common: readonly string[]; // 一直露出的字段
  schema: VbenFormSchema[]; // 全部字段
  used?: Record<string, unknown>; // 正在生效的条件
}>();
const emit = defineEmits<{ search: [values: Record<string, unknown>] }>();

const open = ref(false); // 是否展开其余条件
const extra = computed(() =>
  props.schema.filter((field) => !props.common.includes(field.fieldName)),
);
// 收起来的条件仍在生效时必须让人知道。
const hidden = computed(
  () => extra.value.filter((field) => props.used?.[field.fieldName]).length,
);

// 只改显示，不卸载字段，已填的内容不会丢。
function fields() {
  return props.schema.map((field) => ({
    ...field,
    formItemClass:
      open.value || props.common.includes(field.fieldName) ? '' : 'hidden',
  }));
}
const [Form, api] = useVbenForm({
  schema: fields(),
  layout: 'vertical',
  commonConfig: {
    componentProps: { class: 'w-full' },
    formItemClass: 'pb-0',
  },
  wrapperClass: 'grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-4',
  actionWrapperClass: 'ticket-query-do',
  // 回车与搜索按钮走相同提交。蓝色主按钮留给页头，搜索用普通按钮。
  submitOnEnter: true,
  submitButtonOptions: { show: false },
  resetButtonOptions: { show: false },
  handleReset: reset,
  handleSubmit: (values) => emit('search', values),
});

// 重置后按表单默认值立即重查。
async function reset() {
  await api.resetForm();
  emit('search', await api.getValues());
}

// 展开和收起只换字段的显示。
function toggle() {
  open.value = !open.value;
  api.setState({ schema: fields() });
}
defineExpose({ api });
</script>
<template>
  <section class="ticket-query">
    <Form>
      <template #submit-before>
        <Button
          v-if="extra.length > 0"
          :aria-expanded="open"
          class="ticket-query-more"
          type="text"
          @click="toggle"
        >
          {{
            hidden
              ? say('query.moreUsed', { count: hidden })
              : say(open ? 'query.less' : 'query.more')
          }}
          <OsIcon :class="{ 'rotate-180': open }" name="down" small />
        </Button>
        <Button @click="reset">{{ $t('personnel.reset') }}</Button>
        <Button @click="api.validateAndSubmitForm()">
          {{ $t('personnel.search') }}
        </Button>
      </template>
    </Form>
  </section>
</template>
<style scoped>
/* 手机上三个按钮占满一行。 */
@media (width <= 760px) {
  .ticket-query :deep(.ticket-query-do) {
    grid-column: 1 / -1;
  }

  .ticket-query-more {
    margin-right: auto;
  }
}

.ticket-query {
  padding: var(--os-s3) var(--os-s4) var(--os-s4);
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);
}

/* 操作与输入框底边对齐，始终在最后一列。 */
.ticket-query :deep(.ticket-query-do) {
  display: flex;
  grid-column: -2 / -1;
  gap: var(--os-s2);
  align-items: center;
  align-self: end;
  justify-content: flex-end;
  padding: 0;
}

.ticket-query-more {
  display: inline-flex;
  gap: var(--os-s1);
  align-items: center;
}
</style>
