<script setup lang="ts">
// 清单的查询条件：姓名、门店、日期直接露出，其余收进「更多筛选」。
import type { DailyForm } from './roster-daily';

import { computed, reactive, ref, useId } from 'vue';

import { $t } from '@vben/locales';

import { OsIcon } from '#/components/os';

const props = defineProps<{
  /** 第一次打开时的姓名或工号，来自顶栏的查找。 */
  initial?: string;
  /** 后端给的可选项，没给的那一项留空。 */
  options: Record<string, { label: string; value: string }[]>;
}>();
const emit = defineEmits<{ search: [values: DailyForm] }>();

const t = (key: string) => $t(`personnelRoster.${key}`); // 条件名称
const id = useId(); // 控件编号前缀
const extra = ['company', 'department', 'position', 'status'] as const; // 收起的条件
const expanded = ref(false); // 更多筛选是否展开

// 空的一份条件，重置和失权都回到这里。
function blank(search?: string) {
  return {
    company: undefined,
    day: undefined,
    department: undefined,
    position: undefined,
    search: search ?? '',
    status: undefined,
    store: undefined,
  } as Record<
    'day' | 'search' | 'store' | (typeof extra)[number],
    string | undefined
  >;
}
const form = reactive(blank(props.initial));
const used = computed(() => extra.filter((key) => form[key]).length); // 收起后仍标出用了几项

// 提交的是一份副本，继续填写不影响已经查出的名单。
function submit() {
  emit('search', { ...form });
}

// 名册页回填日期或姓名，只改显示，不触发查询。
function fill(values: DailyForm = {}, fresh = false) {
  if (fresh) Object.assign(form, blank());
  Object.assign(form, values);
}

// 重置后马上按空条件重新查。
function reset() {
  fill({}, true);
  submit();
}

// 下拉可以按名称搜，没有可选项时也照常显示。
function choices(key: string) {
  return {
    allowClear: true,
    id: `${id}-${key}`,
    optionFilterProp: 'label',
    options: props.options[key] ?? [],
    placeholder: t(key === 'status' ? 'ALL' : 'choose'),
    showSearch: true,
  };
}
defineExpose({ fill });
</script>

<template>
  <form
    :aria-label="$t('osRoster.filters')"
    class="filters"
    role="search"
    @submit.prevent="submit"
  >
    <div class="filters-main">
      <div class="filters-field filters-search">
        <label :for="`${id}-search`">{{ t('search') }}</label>
        <a-input
          :id="`${id}-search`"
          v-model:value="form.search"
          allow-clear
          autocomplete="off"
          :placeholder="t('keyword')"
        />
      </div>
      <!-- 手机上门店和日期跟着更多筛选一起展开。 -->
      <div class="filters-field" :class="{ 'filters-wide': !expanded }">
        <label :for="`${id}-store`">{{ t('store') }}</label>
        <a-select v-model:value="form.store" v-bind="choices('store')" />
      </div>
      <div class="filters-field" :class="{ 'filters-wide': !expanded }">
        <label :for="`${id}-day`">{{ t('day') }}</label>
        <a-date-picker
          :id="`${id}-day`"
          v-model:value="form.day"
          :placeholder="t('today')"
          value-format="YYYY-MM-DD"
        />
      </div>
      <div class="filters-actions">
        <a-button html-type="submit">{{ $t('personnel.search') }}</a-button>
        <button
          :aria-controls="`${id}-more`"
          :aria-expanded="expanded"
          class="filters-more"
          type="button"
          @click="expanded = !expanded"
        >
          {{ $t('osRoster.more') }}
          <span v-if="used">{{ $t('osRoster.used', { count: used }) }}</span>
          <OsIcon :class="{ 'rotate-180': expanded }" name="down" small />
        </button>
        <a-button data-reset type="text" @click="reset">
          {{ $t('personnel.reset') }}
        </a-button>
      </div>
    </div>
    <div v-show="expanded" :id="`${id}-more`" class="filters-extra">
      <div v-for="key in extra" :key="key" class="filters-field">
        <label :for="`${id}-${key}`">{{ t(key) }}</label>
        <a-select v-model:value="form[key]" v-bind="choices(key)" />
      </div>
    </div>
  </form>
</template>

<style scoped>
.filters {
  display: grid;
  gap: var(--os-s3);
}

.filters-main,
.filters-extra {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s3);
  align-items: flex-end;
}

.filters-field {
  display: grid;
  flex: 0 1 200px;
  gap: var(--os-s1);
  min-width: 0;

  /* 手机上一行一个，不挤成两列。 */
  @media (width <= 760px) {
    flex: 1 1 100%;
  }
}

.filters-field label {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.filters-field > :deep(*) {
  width: 100%;
}

.filters-search {
  flex-basis: 260px;
}

.filters-wide {
  @media (width <= 760px) {
    display: none;
  }
}

.filters-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  align-items: center;
}

.filters-more {
  display: inline-flex;
  gap: var(--os-s1);
  align-items: center;
  min-height: var(--os-ctl);
  padding: 0 var(--os-s2);
  color: var(--os-ink);
  border-radius: var(--os-r-md);

  &:hover {
    background: var(--os-hover);
  }
}

.filters-more span {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}
</style>
