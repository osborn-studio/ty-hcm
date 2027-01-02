<script setup lang="ts">
// 页面只渲染本次获权名单，查询条件与已提交条件分开。
import type { createRoster } from './use-roster';

import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue';

import { OsStatus } from '#/components/os';

import { takeReturn } from './roster-context';
import {
  firstPage,
  initialFilters,
  nextPage,
  restoreFilters,
} from './roster-query';

import './roster-look.css';

const props = defineProps<{ model: ReturnType<typeof createRoster> }>();
const emit = defineEmits<{ open: [key: string, scroll: number] }>();
const form = reactive(initialFilters());
const state = props.model.state;
const table = ref<HTMLElement>();
const invalid = ref(false);
const none = '没有记录'; // 没有值时写成文字
const labels: Record<string, string> = {
  ACTIVE: '在职',
  PENDING: '待入职',
  HISTORY: '历史',
  EXITED: '离职',
  BLOCKED: '受阻',
  APPROVED: '已批准',
  SUBMITTED: '已提交',
  APPLIED: '已生效',
};
// 受阻是问题，已生效是完成，其余只作说明。
function kind(status?: string) {
  if (status === 'BLOCKED') return 'bad';
  return status === 'APPLIED' ? 'good' : 'note';
}
const messages: Record<string, string> = {
  idle: '请选择观察日或月份后查询',
  loading: '正在核对权限并读取名册…',
  empty: '当前条件下没有员工',
  denied: '当前没有名册访问权限',
  conflict: '名册已更新，请重新查询',
  network: '网络连接中断，请重试',
  busy: '请求较多，请稍后重试',
  error: '暂时无法读取名册，请重试',
};

// 分项口径保留零和未返回两种语义。
const counts = computed(() => [
  ['总行数', state.data?.total],
  ['人数', state.data?.people],
  ['雇佣数', state.data?.employments],
  ['任职段数', state.data?.segments],
]);
const current = computed(() => state.query?.page ?? 1);
const pages = computed(() =>
  Math.ceil((state.data?.total ?? 0) / (state.query?.size ?? 20)),
);

// 从首页重新检索，不复用旧快照。
function search() {
  invalid.value = false;
  try {
    void props.model.search(firstPage(form));
  } catch {
    props.model.dispose();
    invalid.value = true;
  }
}

// 清空工号后仍使用明确选择的观察期间。
function reset() {
  form.staffNo = '';
  search();
}

// 翻页始终依照已提交条件。
function turn(page: number) {
  const query = state.query;
  if (!query?.snapshot) return;
  Object.assign(form, restoreFilters(query));
  void props.model.search(nextPage(query, query.snapshot, page));
}

// 期间类型切换时清除另一输入。
function changePeriod() {
  form.date = '';
  props.model.dispose();
  invalid.value = false;
}

// 失权不保留任何搜索条件。
watch(
  () => state.status,
  (status) => {
    if (status === 'denied') Object.assign(form, initialFilters());
  },
);

// 恢复筛选后先回读获权结果，再恢复滚动位置与焦点。
onMounted(async () => {
  const saved = takeReturn();
  if (!saved) return;
  Object.assign(form, restoreFilters(saved.query));
  await props.model.search(saved.query);
  await nextTick();
  const i = state.data?.items?.findIndex((row) => row.key === saved.key) ?? -1;
  if (!table.value || i < 0) return;
  table.value.scrollTop = saved.scroll;
  const buttons =
    table.value.querySelectorAll<HTMLButtonElement>('[data-detail]');
  buttons[i]?.focus({ preventScroll: true });
});
</script>

<template>
  <section class="roster roster-look" aria-label="员工花名册">
    <header>
      <h1>员工花名册</h1>
      <span>仅显示当前账套内获准查看的员工</span>
    </header>
    <form @submit.prevent="search">
      <label>
        <span>查询期间</span>
        <select v-model="form.period" @change="changePeriod">
          <option value="day">按日</option>
          <option value="month">按月</option>
        </select>
      </label>
      <label>
        <span>{{ form.period === 'day' ? '观察日' : '月份' }}</span>
        <input
          v-model="form.date"
          name="date"
          required
          :type="form.period === 'day' ? 'date' : 'month'"
        />
      </label>
      <label>
        <span>工号</span>
        <input
          v-model="form.staffNo"
          name="staffNo"
          autocomplete="off"
          placeholder="输入完整工号"
        />
      </label>
      <label>
        <span>名册范围</span>
        <select v-model="form.view" @change="form.date && search()">
          <option
            v-for="key in ['ACTIVE', 'PENDING', 'HISTORY', 'EXITED']"
            :key="key"
            :value="key"
          >
            {{ labels[key] }}
          </option>
        </select>
      </label>
      <label>
        <span>统计口径</span>
        <select v-model="form.grain" @change="form.date && search()">
          <option value="PERSON">按人员</option>
          <option value="EMPLOYMENT">按雇佣</option>
          <option value="SEGMENT">按任职段</option>
        </select>
      </label>
      <button class="primary" type="submit">查询</button>
      <button data-reset type="button" @click="reset">清空工号</button>
    </form>
    <p v-if="invalid" role="alert">请核对查询期间</p>
    <p v-else-if="messages[state.status]" role="status">
      {{ messages[state.status] }}
    </p>
    <template v-if="state.data">
      <dl>
        <div v-for="[label, count] in counts" :key="label">
          <dt>{{ label }}</dt>
          <dd>{{ count ?? '没有读到' }}</dd>
        </div>
      </dl>
      <div v-if="state.data.items?.length" ref="table" class="table-area">
        <table aria-label="获权员工" class="roster-grid roster-grid-stack">
          <thead>
            <tr>
              <th
                v-for="label in [
                  '工号',
                  '姓名',
                  '雇佣号',
                  '门店',
                  '岗位',
                  '状态',
                  '操作',
                ]"
                :key="label"
                scope="col"
              >
                {{ label }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in state.data.items" :key="row.key">
              <td data-label="工号">{{ row.staffNo ?? none }}</td>
              <td data-label="姓名">{{ row.name ?? none }}</td>
              <td data-label="雇佣号">{{ row.employmentNo ?? none }}</td>
              <td data-label="门店">{{ row.store ?? none }}</td>
              <td data-label="岗位">{{ row.position ?? none }}</td>
              <td data-label="状态">
                <OsStatus v-if="row.status" :kind="kind(row.status)">
                  {{ labels[row.status] ?? row.status }}
                </OsStatus>
                <template v-else>{{ none }}</template>
              </td>
              <td data-label="操作">
                <button
                  data-detail
                  type="button"
                  :disabled="!row.key || !state.query?.snapshot"
                  @click="
                    row.key && emit('open', row.key, table?.scrollTop ?? 0)
                  "
                >
                  查看详情
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <footer v-if="pages">
        <label>
          <span>每页</span>
          <select v-model.number="form.size" @change="search">
            <option v-for="size in [20, 50, 100]" :key="size" :value="size">
              {{ size }}
            </option>
          </select>
        </label>
        <button
          type="button"
          :disabled="current <= 1 || !state.query?.snapshot"
          @click="turn(current - 1)"
        >
          上一页
        </button>
        <span>第 {{ current }} / {{ pages }} 页</span>
        <button
          data-next
          type="button"
          :disabled="current >= pages || !state.query?.snapshot"
          @click="turn(current + 1)"
        >
          下一页
        </button>
      </footer>
    </template>
  </section>
</template>
<style scoped>
/* 使用统一变量，列表区域独立滚动以便还原所查行。 */
.roster {
  padding: var(--os-s5);
  line-height: var(--os-lh);
  color: var(--os-ink);

  @media (width <= 760px) {
    padding: var(--os-s4);
  }
}

header,
form,
footer,
dl {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s3);
  align-items: center;
}

header {
  justify-content: space-between;
}

h1 {
  margin: 0;
  font-size: var(--os-t-xl);
  font-weight: var(--os-w-bold);
  line-height: var(--os-lh-tight);
}

header span,
dt,
p {
  color: var(--os-ink-2);
}

form {
  align-items: flex-end;
  margin: var(--os-s4) 0;
}

form label {
  display: grid;
  gap: var(--os-s1);
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);

  @media (width <= 760px) {
    width: 100%;
  }
}

input,
select,
button {
  min-height: var(--os-ctl);
  padding: 6px var(--os-s3);
  font: inherit;
  font-size: 16px;
  color: var(--os-ink);
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);
}

button {
  cursor: pointer;
}

button:hover:not(:disabled) {
  background: var(--os-hover);
}

button:disabled {
  color: var(--os-ink-3);
  cursor: default;
}

/* 一屏只有查询这一个主按钮。 */
.primary,
.primary:hover:not(:disabled) {
  color: var(--os-on-action);
  background: var(--os-action);
  border-color: var(--os-action);
}

p {
  padding: var(--os-s6) 0;
}

dl {
  padding: var(--os-s3) 0;
  margin: var(--os-s4) 0;
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);
}

dl div {
  flex: 1;
  min-width: 96px;
  padding: 0 var(--os-s4);
}

dt {
  font-size: var(--os-t-sm);
}

dd {
  margin: 0;
  font-size: var(--os-t-lg);
  font-weight: var(--os-w-bold);
  font-variant-numeric: tabular-nums;
}

.table-area {
  max-height: 52vh;
  padding: 0 var(--os-s4);
  overflow: auto;
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);
}

th {
  position: sticky;
  top: 0;
  background: var(--os-surface);
}

/* 行内动作是黑字加下划线。 */
td button {
  min-height: var(--os-ctl-s);
  padding: 0;
  text-decoration: underline;
  text-decoration-color: var(--os-line-control);
  text-underline-offset: 3px;
  background: none;
  border: 0;
}

footer {
  justify-content: flex-end;
  margin-top: var(--os-s4);
}

footer select {
  margin-left: var(--os-s2);
}
</style>
