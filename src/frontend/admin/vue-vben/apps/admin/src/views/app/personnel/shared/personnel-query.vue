<script setup lang="ts">
// 三列查询区，重置后按表单默认值重新查询。手机上先收起，点开再填。
import type { VbenFormSchema } from '../../../../adapter/form';

import { ref, useId } from 'vue';

import { $t } from '@vben/locales';

import { useVbenForm } from '../../../../adapter/form';
import OsIcon from '../../../../components/os/os-icon.vue';

const props = defineProps<{ schema: VbenFormSchema[] }>(); // 使用已注册的表单字段
const emit = defineEmits<{ search: [values: Record<string, unknown>] }>(); // 对外只发送查询值

const open = ref(false); // 手机上是否展开，电脑上始终展开
const used = ref(0); // 上次查询用了几个条件，收起后也看得见
const id = useId();

// 记下有值的条件数，再把查询值交给业务页。
function search(values: Record<string, unknown>) {
  used.value = Object.values(values).filter((value) =>
    Array.isArray(value) ? value.length > 0 : !!value,
  ).length;
  emit('search', values);
}

const [Form, api] = useVbenForm({
  schema: props.schema,
  commonConfig: {
    labelWidth: 100,
    componentProps: { class: 'w-full' },
    formItemClass: 'pb-0',
  },
  wrapperClass: 'grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3',
  actionWrapperClass: 'col-span-1 col-end-[-1] pb-0',
  // 操作靠右，回车与搜索按钮走相同提交。
  showCollapseButton: false,
  collapsed: false,
  submitOnEnter: true,
  handleReset: reset,
  handleSubmit: search,
  resetButtonOptions: { content: $t('personnel.reset') },
  submitButtonOptions: { content: $t('personnel.search') },
});
// 保留页面提供的日期和其他默认值。
async function reset() {
  await api.resetForm();
  search(await api.getValues());
}
defineExpose({ api });
</script>

<template>
  <section class="personnel-query" :class="{ 'personnel-query-open': open }">
    <button
      :aria-controls="id"
      :aria-expanded="open"
      class="personnel-query-toggle"
      type="button"
      @click="open = !open"
    >
      {{ $t('personnel.filters') }}
      <span v-if="used > 0">{{
        $t('personnel.filtersUsed', { n: used })
      }}</span>
      <OsIcon name="down" small />
    </button>
    <div :id="id" class="personnel-query-form"><Form /></div>
  </section>
</template>

<style scoped>
/* 收起时整段不显示，键盘和读屏也不会进去。 */
.personnel-query-form {
  @media (width <= 760px) {
    display: none;
  }
}

.personnel-query-open .personnel-query-form {
  @media (width <= 760px) {
    display: block;
    padding: var(--os-s2) 0 var(--os-s4);
  }
}

.personnel-query {
  flex: none;
  padding: var(--os-s3) var(--os-s4);
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);

  @media (width <= 760px) {
    padding: 0 var(--os-s4);
  }
}

/* 电脑上条件一直展开，不需要这个按钮。 */
.personnel-query-toggle {
  display: none;

  @media (width <= 760px) {
    display: flex;
    gap: var(--os-s2);
    align-items: center;
    width: 100%;
    min-height: var(--os-ctl);
    font-weight: var(--os-w-medium);
  }
}

.personnel-query-toggle span {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.personnel-query-toggle svg {
  margin-left: auto;
}

.personnel-query-open .personnel-query-toggle svg {
  transform: rotate(180deg);
}

/* 蓝色留给页面唯一的主按钮，搜索用普通按钮。 */
.personnel-query :deep(.ant-btn-primary) {
  color: var(--os-ink);
  background: var(--os-surface);
  border-color: var(--os-line-control);
  box-shadow: none;
}

.personnel-query :deep(.ant-btn-primary:hover) {
  color: var(--os-action);
  border-color: var(--os-action);
}
</style>
