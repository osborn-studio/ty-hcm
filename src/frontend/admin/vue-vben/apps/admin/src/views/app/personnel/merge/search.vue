<script setup lang="ts">
// 使用当前名册查找另一份档案，选择时按同一快照回读。
import type { DailyQuery, DailyRow } from '../roster-daily';
import type { RecordLine } from './pair';

import { ref, shallowRef } from 'vue';

import { personnelFailure, personnelPaging, usePersonnel } from '#/api';

import { selectedDetail } from '../detail/model';
import { dailyPage, dailyRequest } from '../roster-daily';
import { PersonnelState } from '../shared';
import { text as t } from './display';

const props = defineProps<{ here: RecordLine }>();
const emit = defineEmits<{ select: [value?: RecordLine] }>();
const { roster } = usePersonnel();
const query = shallowRef<DailyQuery>({}); // 最近查询
const rows = shallowRef<DailyRow[]>([]); // 当前页
const input = ref(''); // 姓名或工号
const count = ref(0); // 只用获权总数
const state = ref<'empty' | 'failed' | 'loading' | 'ready'>('ready'); // 查询状态
const error = ref(''); // 安全文案
let serial = 0; // 拒绝迟到响应

// 分页固定使用首页快照和查询日期。
function pageQuery(page: number) {
  const paging = personnelPaging({ page, pageSize: 20 }, 'size');
  return dailyRequest(
    {
      search: page === 1 ? input.value : query.value.search,
      day: page === 1 ? undefined : query.value.day,
    },
    'ALL',
    paging,
    page === 1 ? undefined : query.value.snapshot,
  );
}

// 只在输入完整条件后查询，按授权结果分页。
async function search(page = 1) {
  if (!input.value.trim()) return;
  const ticket = ++serial;
  state.value = 'loading';
  emit('select');
  const request = pageQuery(page);
  try {
    const result = await roster.ListDaily(request);
    if (ticket !== serial) return;
    const data = dailyPage(result, request.snapshot);
    query.value = { ...request, day: result.day, snapshot: result.snapshot };
    rows.value = data.items.filter(
      (row) => row.key !== props.here.key && !row.progress,
    );
    count.value = data.total;
    state.value = rows.value.length > 0 ? 'ready' : 'empty';
  } catch (error_) {
    fail(ticket, error_);
  }
}

// 不在网址携带姓名、证件或工号。
async function select(row: DailyRow) {
  const ticket = ++serial;
  const request = { ...query.value, key: row.key };
  state.value = 'loading';
  try {
    const result = await roster.DetailDaily(request);
    const data: RecordLine = selectedDetail(request, result);
    if (ticket !== serial) return;
    if (!data.personNo || data.personNo === props.here.personNo)
      throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
    rows.value = [];
    count.value = 0;
    input.value = [data.fields?.name, data.fields?.staffNo].join(' ');
    state.value = 'ready';
    emit('select', data);
  } catch (error_) {
    fail(ticket, error_);
  }
}

// 失败时不展示上次结果。
function fail(ticket: number, cause: unknown) {
  if (ticket !== serial) return;
  error.value = personnelFailure(cause) === 409 ? 'reselect' : 'failed';
  state.value = 'failed';
}
</script>

<template>
  <h3 class="mb-3 text-base font-semibold">{{ t('choose') }}</h3>
  <div class="flex items-center gap-3">
    <strong class="min-w-24 text-right">{{ t('other') }}</strong>
    <a-input-search
      v-model:value="input"
      :placeholder="t('search')"
      autocomplete="off"
      @search="search()"
    />
  </div>
  <PersonnelState
    :state="state"
    :empty-text="t('empty')"
    :message="error && t(error)"
    @retry="search()"
  >
    <a-button
      v-for="item in rows"
      :key="item.key"
      type="link"
      @click="select(item)"
    >
      {{ item.fields?.name }} · {{ t('staffNo') }} {{ item.fields?.staffNo }}
      {{ item.names?.company }}
    </a-button>
  </PersonnelState>
  <a-space v-if="count > 20 && query.page">
    <a-button :disabled="query.page <= 1" @click="search(query.page - 1)">
      {{ t('back') }}
    </a-button>
    <a-button
      :disabled="query.page * 20 >= count"
      @click="search(query.page + 1)"
    >
      {{ t('more') }}
    </a-button>
  </a-space>
</template>
