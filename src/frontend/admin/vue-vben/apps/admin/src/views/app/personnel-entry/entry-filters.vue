<script setup lang="ts">
// 清单的查询条件：姓名、门店、日期直接露出，公司和等谁收进「更多筛选」。
import type { Choice } from './presentation';

import { computed, reactive, ref, useId } from 'vue';

import { $t } from '@vben/locales';

import OsIcon from '../../../components/os/os-icon.vue';
import { label, waitingChoices } from './presentation';

const props = defineProps<{
  companies: Choice[]; // 看得见的公司，没有就不显示这一项
  stores: Choice[]; // 看得见的门店
}>();
const emit = defineEmits<{ search: [values: Record<string, unknown>] }>();

const id = useId(); // 控件编号前缀
const expanded = ref(false); // 更多筛选是否展开
const extra = ['companyKey', 'waiting'] as const; // 收起的条件
const form = reactive(blank());
const used = computed(() => extra.filter((key) => form[key]).length); // 收起后仍标出用了几项

// 空的一份条件，重置也回到这里。
function blank() {
  return {
    companyKey: undefined as string | undefined,
    dates: undefined as [string, string] | undefined,
    keyword: '',
    storeId: undefined as string | undefined,
    waiting: undefined as string | undefined,
  };
}

// 提交的是一份副本，继续填写不影响已经查出的清单。
function submit() {
  emit('search', { ...form });
}

// 重置后马上按空条件重新查。
function reset() {
  Object.assign(form, blank());
  submit();
}

// 下拉可以按名称搜。
function choices(key: 'storeId' | (typeof extra)[number]) {
  const options = { companyKey: props.companies, storeId: props.stores };
  return {
    allowClear: true,
    id: `${id}-${key}`,
    optionFilterProp: 'label',
    options: key === 'waiting' ? waitingChoices() : options[key],
    placeholder: $t('ui.placeholder.select'),
    showSearch: true,
  };
}
</script>

<template>
  <form
    :aria-label="$t('personnel.filters')"
    class="entry-filters"
    role="search"
    @submit.prevent="submit"
  >
    <div class="entry-filters-row">
      <div class="entry-filters-field">
        <label :for="`${id}-keyword`">{{ label('keyword') }}</label>
        <a-input
          :id="`${id}-keyword`"
          v-model:value="form.keyword"
          allow-clear
          autocomplete="off"
          :placeholder="$t('osEntry.list.name')"
        />
      </div>
      <!-- 手机上门店和日期跟着更多筛选一起展开。 -->
      <div
        v-if="stores.length > 0"
        class="entry-filters-field"
        :class="{ 'entry-filters-wide': !expanded }"
      >
        <label :for="`${id}-storeId`">{{ label('storeId') }}</label>
        <a-select v-model:value="form.storeId" v-bind="choices('storeId')" />
      </div>
      <div
        class="entry-filters-field entry-filters-dates"
        :class="{ 'entry-filters-wide': !expanded }"
      >
        <label :for="`${id}-dates`">{{ label('dates') }}</label>
        <a-range-picker
          :id="`${id}-dates`"
          v-model:value="form.dates"
          value-format="YYYY-MM-DD"
        />
      </div>
      <div class="entry-filters-actions">
        <a-button html-type="submit">{{ $t('personnel.search') }}</a-button>
        <button
          :aria-controls="`${id}-more`"
          :aria-expanded="expanded"
          class="entry-filters-more"
          type="button"
          @click="expanded = !expanded"
        >
          {{ $t('osEntry.list.more') }}
          <span v-if="used">{{
            $t('personnel.filtersUsed', { n: used })
          }}</span>
          <OsIcon :class="{ 'rotate-180': expanded }" name="down" small />
        </button>
        <a-button type="text" @click="reset">
          {{ $t('personnel.reset') }}
        </a-button>
      </div>
    </div>
    <div v-show="expanded" :id="`${id}-more`" class="entry-filters-row">
      <div v-if="companies.length > 0" class="entry-filters-field">
        <label :for="`${id}-companyKey`">{{ label('companyKey') }}</label>
        <a-select
          v-model:value="form.companyKey"
          v-bind="choices('companyKey')"
        />
      </div>
      <div class="entry-filters-field">
        <label :for="`${id}-waiting`">{{ label('waiting') }}</label>
        <a-select v-model:value="form.waiting" v-bind="choices('waiting')" />
      </div>
    </div>
  </form>
</template>

<style scoped>
.entry-filters {
  display: grid;
  flex: none;
  gap: var(--os-s3);
}

.entry-filters-row {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s3);
  align-items: flex-end;
}

.entry-filters-field {
  display: grid;
  flex: 0 1 200px;
  gap: var(--os-s1);
  min-width: 0;

  /* 手机上一行一个，不挤成两列。 */
  @media (width <= 760px) {
    flex: 1 1 100%;
  }
}

.entry-filters-field label {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.entry-filters-field > :deep(*) {
  width: 100%;
}

.entry-filters-dates {
  flex-basis: 260px;
}

.entry-filters-wide {
  @media (width <= 760px) {
    display: none;
  }
}

.entry-filters-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  align-items: center;
}

.entry-filters-more {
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

.entry-filters-more span {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}
</style>
