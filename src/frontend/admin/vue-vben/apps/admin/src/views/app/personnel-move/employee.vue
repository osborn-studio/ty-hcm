<script setup lang="ts">
// 图42只从当日花名册按完整姓名、工号或详情带入的行查找。
import type { DailyQuery, DailyRow } from '../personnel/roster-daily';
import type { Employee } from './intent';
import type { Kind } from './list';

import {
  computed,
  onBeforeUnmount,
  onMounted,
  ref,
  shallowRef,
  useId,
} from 'vue';

import {
  DatePicker as ADatePicker,
  Form as AForm,
  FormItem as AFormItem,
  Radio as ARadio,
  RadioGroup as ARadioGroup,
} from 'ant-design-vue';

import {
  personnelLabel,
  personnelMessage,
  personnelPaging,
  usePersonnel,
} from '#/api';
import { OsCard, OsNotice } from '#/components/os';
import { say } from '#/views/app/workflow/tickets/text';

import { isProbation, selectedDetail } from '../personnel/detail/model';
import { takeDaily } from '../personnel/roster-context';
import {
  dailyPage,
  dailyRequest,
  dailySession,
  dayQuery,
} from '../personnel/roster-daily';
import { selectionKey } from './directory';
import { kindsFor } from './list';
import { t } from './presentation';
import { activePosts } from './rules';

type Source = { query: DailyQuery; version?: string }; // 选人时的定位
const props = defineProps<{
  initial?: string;
  locked?: boolean;
  regularize?: boolean;
}>(); // 名册入口
// 选中的员工、公司日期，以及查看变动前工资要用的名册定位和权限版本
const emit = defineEmits<{
  select: [employee?: DailyRow, day?: string, source?: Source];
}>();
const kind = defineModel<Kind>('kind'); // 当前唯一业务类型
const date = defineModel<string>('date'); // 公司日期原文
const uid = useId(); // 把标签和控件连起来
const dates: Partial<Record<Kind, string>> = {
  PROBATION: 'regularDate',
  PART_TIME: 'partStart',
  SECONDMENT: 'supportStart',
  END_PART: 'partLast',
  END_SUPPORT: 'supportEnd',
};
let query: DailyQuery = {}; // 上次查询的时间和快照
const employee = shallowRef<DailyRow>(); // 已复核详情
const options = shallowRef<{ label: string; value: string }[]>([]); // 仅保留获权姓名和工号
// 已正式的员工不再办转正，未开始及已结束的工作不再受理提前结束。
const available = computed(() => {
  const row: Employee | undefined = employee.value;
  if (!row) return [];
  const posts = activePosts(row.posts, query.day);
  return kindsFor({ actions: row.actions, posts }).filter(
    (item) => item !== 'PROBATION' || isProbation(employee.value ?? {}),
  );
});
const session = dailySession(); // 隔离迟到响应
const api = usePersonnel(reset);
const error = ref(''); // 安全错误
const busy = ref(false);
const more = ref(false); // 同一筛选还有下一页
let lookup: ReturnType<typeof setTimeout>;

// 清理候选或更换上下文时丢弃原填写。
function reset() {
  clearTimeout(lookup);
  session.clear();
  options.value = [];
  query = {};
  busy.value = more.value = false;
  clearEmployee();
}

// 当前人失效时下游表单也清空。
function clearEmployee() {
  employee.value = undefined;
  kind.value = undefined;
  date.value = undefined;
  error.value = '';
  emit('select');
}

// 不用内部键填补姓名。
function option(row: DailyRow) {
  const label = [
    row.fields?.name,
    row.fields?.staffNo,
    row.names?.store,
    row.names?.company,
  ]
    .filter(Boolean)
    .join(' · ');
  return row.key && label ? [{ value: row.key, label }] : [];
}

// 开始检索后旧候选不能再选。
function search(text: string) {
  clearTimeout(lookup);
  session.clear();
  options.value = employee.value ? option(employee.value) : [];
  more.value = false;
  lookup = setTimeout(() => void load(text), 280);
}

// 用原名册条件和同一业务日期分页。
function request(text: string, page: number) {
  const paging = personnelPaging({ page, pageSize: 20 }, 'size');
  return dailyRequest(
    { search: text, day: page > 1 ? query.day : undefined },
    'ACTIVE',
    paging,
    page > 1 ? query.snapshot : undefined,
  );
}

// 详情复验后才能设置当前员工。
function choose(row: DailyRow, version?: string) {
  employee.value = row;
  options.value = option(row);
  emit('select', row, query.day, {
    query: { ...query, key: row.key },
    version,
  });
  if (props.regularize && available.value.includes('PROBATION'))
    kind.value = 'PROBATION';
}

// 翻页沿用当前名册快照。
async function load(text = '', page = 1) {
  const valid = session.start();
  busy.value = true;
  error.value = '';
  try {
    const req = request(text, page);
    const reply = await api.roster.ListDaily(req);
    if (!valid()) return;
    const result = dailyPage(reply, req.snapshot);
    query = dayQuery(req, reply);
    const prior = page > 1 ? options.value : [];
    options.value = [...prior, ...result.items.flatMap((row) => option(row))];
    more.value = page * 20 < result.total;
  } catch (error_) {
    if (valid()) error.value = personnelMessage(error_);
  } finally {
    if (valid()) busy.value = false;
  }
}

// 详情定位以完整快照为准，失效绝不选相邻人员。
async function select(key?: string) {
  clearTimeout(lookup);
  const valid = session.start();
  clearEmployee();
  if (!key) {
    busy.value = false;
    return;
  }
  const req = { ...query, key };
  busy.value = true;
  try {
    const data = await api.roster.DetailDaily(req);
    if (!valid()) return;
    choose(selectedDetail(req, data), data.accessVersion);
  } catch (error_) {
    if (valid()) error.value = personnelMessage(error_);
  } finally {
    if (valid()) busy.value = false;
  }
}

// 路由只提供不透明行键，不在地址中传姓名和工号。
onMounted(async () => {
  if (!props.initial) return load();
  const source = takeDaily(
    props.regularize ? 'regularize' : 'move',
    props.initial,
  );
  if (!source) {
    error.value = t('rosterAgain');
    return;
  }
  query = source;
  await select(source.key);
});
onBeforeUnmount(() => {
  clearTimeout(lookup);
  session.clear();
});
</script>

<template>
  <OsCard :title="t('select')">
    <AForm layout="vertical" :disabled="locked">
      <div class="grid gap-x-4 md:grid-cols-2">
        <AFormItem :html-for="`${uid}-who`" required :label="t('employee')">
          <a-select
            :id="`${uid}-who`"
            show-search
            allow-clear
            :value="selectionKey(employee?.key, options)"
            :options="options"
            :loading="busy"
            :placeholder="t('search')"
            :filter-option="false"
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
        </AFormItem>
        <AFormItem
          :html-for="`${uid}-day`"
          required
          :label="t((kind && dates[kind]) || 'effectiveOn')"
        >
          <ADatePicker
            :id="`${uid}-day`"
            v-model:value="date"
            class="w-full"
            value-format="YYYY-MM-DD"
          />
        </AFormItem>
      </div>
      <!-- 只展示员工当前获准的类型。 -->
      <AFormItem
        v-if="available.length > 0"
        required
        :label="t('moveType')"
        class="mb-0"
      >
        <ARadioGroup v-model:value="kind">
          <ARadio v-for="value in available" :key="value" :value="value">
            {{ personnelLabel('move', value) }}
          </ARadio>
        </ARadioGroup>
      </AFormItem>
      <OsNotice v-if="error || (employee && available.length === 0)" kind="bad">
        {{ error || say('moveEdit.noKind') }}
      </OsNotice>
    </AForm>
  </OsCard>
</template>
