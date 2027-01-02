<script setup lang="ts">
// 图46花名册一次性带入，或以完整姓名、工号从当日在职页选人。
import type { DailyQuery, DailyRow } from '../personnel/roster-daily';
import type { Employee } from './issue';

import { onBeforeUnmount, onMounted, ref, shallowRef, useId } from 'vue';

import { personnelMessage, personnelPaging, usePersonnel } from '#/api';
import { OsNotice } from '#/components/os';

import { takeDaily } from '../personnel/roster-context';
import {
  dailyPage,
  dailyRequest,
  dailySession,
  dayQuery,
} from '../personnel/roster-daily';
import { employeeLabel, initialEmployee } from './employee';
import { t } from './presentation';

// 把标签和控件连起来
const props = defineProps<{
  employee?: Employee;
  initial?: string;
  locked: boolean;
}>(); // 原始名册入口
const emit = defineEmits<{
  select: [employee?: Employee, source?: DailyQuery];
}>();
const uid = useId(); // 仅返回已核验的工作
const api = usePersonnel(reset);
const session = dailySession(); // 同一时间只接收最新查询
const choices = shallowRef<{ label: string; value: string }[]>([]); // 获权选项
const busy = ref(false); // 加载提示
const more = ref(false); // 下一页
const error = ref(''); // 可展示错误
let query: DailyQuery = {}; // 当前快照及日期
let timer: ReturnType<typeof setTimeout>;

// 清理定时器及上次读取。
function reset() {
  clearTimeout(timer);
  session.clear();
  query = {};
  choices.value = [];
  more.value = busy.value = false;
}

// 搜索时不以业务键替代姓名。
function option(row: DailyRow) {
  const label = employeeLabel(row);
  return row.key && label ? [{ label, value: row.key }] : [];
}

// 原快照与公司日期随翻页传回。
function requestFor(search: string, page: number) {
  const paging = personnelPaging({ page, pageSize: 20 }, 'size');
  return dailyRequest(
    { search, day: query.day },
    'ACTIVE',
    paging,
    query.snapshot,
  );
}

// 首次与翻页使用同一套列表规则。
async function load(search = '', page = 1) {
  const current = session.start();
  busy.value = true;
  try {
    const req = requestFor(search, page);
    const reply = await api.roster.ListDaily(req);
    if (!current()) return;
    const { items, total } = dailyPage(reply, query.snapshot);
    query = dayQuery(req, reply);
    choices.value = [...choices.value, ...items.flatMap((x) => option(x))];
    more.value = page * 20 < total;
  } catch (error_) {
    if (current()) error.value = personnelMessage(error_);
  } finally {
    if (current()) busy.value = false;
  }
}

// 输入变化时丢弃旧候选。
function search(text: string) {
  reset();
  error.value = '';
  timer = setTimeout(() => void load(text), 280);
}

// 名册入口失效时直接提示回原页重选。
function failure(reason: unknown) {
  return props.initial === undefined
    ? personnelMessage(reason)
    : t('chooseAgain');
}

// 由名册进入时消费一次，主动选择时取刚读取的查询。
async function details(key: string) {
  const source =
    props.initial === undefined ? { ...query, key } : takeDaily('exit', key);
  const employee = await initialEmployee(
    key,
    () => source,
    api.roster.DetailDaily,
  );
  return { employee, source };
}

// 仅处理当前选择，返回失效的入口不代选他人。
async function select(key?: string) {
  clearTimeout(timer);
  const current = session.start();
  emit('select');
  if (!key) return search('');
  busy.value = true;
  error.value = '';
  try {
    const { employee, source } = await details(key);
    if (current()) emit('select', employee, source);
  } catch (error_) {
    if (current()) error.value = failure(error_);
  } finally {
    if (current()) busy.value = false;
  }
}

// 已有稿锁定原人，名册快捷入口只消费一次。
onMounted(() => {
  if (props.locked) return;
  if (props.initial === undefined) void load();
  else if (props.initial) void select(props.initial);
  else error.value = t('chooseAgain');
});
onBeforeUnmount(reset);
</script>
<template>
  <div>
    <!-- 外层表单的标签连不到这里，给读屏补一个。 -->
    <label class="sr-only" :for="uid">{{ t('employee') }}</label>
    <a-input
      v-if="locked || initial !== undefined"
      :id="uid"
      readonly
      :value="employee && employeeLabel(employee)"
    />
    <a-select
      v-else
      :id="uid"
      class="w-full"
      allow-clear
      show-search
      :filter-option="false"
      :loading="busy"
      :placeholder="t('search')"
      :options="choices"
      :value="employee?.key"
      @search="search"
      @change="select"
    />
    <a-button
      v-if="more"
      type="link"
      :disabled="busy"
      @click="load(query.search, (query.page ?? 1) + 1)"
    >
      {{ t('more') }}
    </a-button>
    <OsNotice v-if="error" class="mt-2" kind="bad">{{ error }}</OsNotice>
  </div>
</template>
