<script setup lang="ts">
// 页面只渲染本次获权名单，查询条件与已提交条件分开。
import type { createRoster } from './use-roster';

import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue';

import { takeReturn } from './roster-context';
import {
  firstPage,
  initialFilters,
  nextPage,
  restoreFilters,
} from './roster-query';

const props = defineProps<{ model: ReturnType<typeof createRoster> }>();
const emit = defineEmits<{ open: [key: string, scroll: number] }>();
const form = reactive(initialFilters());
const state = props.model.state;
const table = ref<HTMLElement>();
const invalid = ref(false);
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
  <section class="roster" aria-label="员工花名册">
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
          <dd>{{ count ?? '—' }}</dd>
        </div>
      </dl>
      <div v-if="state.data.items?.length" ref="table" class="table-area">
        <table aria-label="获权员工">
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
              >
                {{ label }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in state.data.items" :key="row.key">
              <td>{{ row.staffNo ?? '—' }}</td>
              <td>{{ row.name ?? '—' }}</td>
              <td>{{ row.employmentNo ?? '—' }}</td>
              <td>{{ row.store ?? '—' }}</td>
              <td>{{ row.position ?? '—' }}</td>
              <td>{{ labels[row.status ?? ''] ?? row.status ?? '—' }}</td>
              <td>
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
/* 使用平台主题，列表区域独立滚动以便还原所查行。 */
.roster {
  padding: 24px;
  margin: 20px;
  color: hsl(var(--foreground, 220 25% 18%));
  background: hsl(var(--card, 0 0% 100%));
  border-radius: 12px;
}

header,
form,
footer,
dl {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  align-items: center;
}

header {
  justify-content: space-between;
}

h1 {
  margin: 0;
  font-size: 22px;
  font-weight: 600;
}

header span,
dt,
p {
  color: hsl(var(--muted-foreground, 215 16% 40%));
}

form {
  align-items: flex-end;
  margin: 22px 0;
}

form label {
  display: grid;
  gap: 6px;
  font-size: 13px;
}

input,
select,
button {
  min-height: 36px;
  padding: 6px 12px;
  font: inherit;
  color: inherit;
  background: transparent;
  border: 1px solid hsl(var(--border, 214 25% 85%));
  border-radius: 6px;
}

button {
  cursor: pointer;
}

button:hover:not(:disabled),
input:focus,
select:focus {
  border-color: #2563eb;
}

button:disabled {
  cursor: default;
  opacity: 0.5;
}

.primary {
  color: white;
  background: #215ac6;
  border-color: #215ac6;
}

p {
  padding: 40px 0;
  text-align: center;
}

dl {
  gap: 0;
  padding: 14px 0;
  margin: 18px 0;
  background: hsl(var(--muted, 215 40% 97%));
  border-radius: 8px;
}

dl div {
  flex: 1;
  min-width: 80px;
  padding: 0 18px;
}

dt {
  font-size: 13px;
}

dd {
  margin: 4px 0 0;
  font-size: 21px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}

.table-area {
  max-height: 52vh;
  overflow: auto;
}

table {
  width: 100%;
  text-align: left;
  border-collapse: collapse;
}

th,
td {
  padding: 12px 16px;
  white-space: nowrap;
  border-bottom: 1px solid hsl(var(--border, 214 25% 90%));
}

th {
  position: sticky;
  top: 0;
  font-weight: 500;
  background: hsl(var(--muted, 215 40% 97%));
}

td button {
  min-height: 28px;
  padding: 0;
  color: hsl(var(--primary, 218 75% 45%));
  border: none;
}

footer {
  justify-content: flex-end;
  margin-top: 18px;
}

footer select {
  margin-left: 8px;
}
</style>
