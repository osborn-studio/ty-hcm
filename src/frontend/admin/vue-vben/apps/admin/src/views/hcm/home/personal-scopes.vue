<script lang="ts" setup>
// 本人数据范围只读组件，普通展示不泄露内部标识或原始时刻。
import type { HcmPersonalScopes } from '#/api';

import {
  getCurrentInstance,
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  onMounted,
  ref,
  shallowRef,
  watch,
} from 'vue';

import { $t } from '@vben/locales';

import { useHcmAllocations } from '#/api';
import { OsCard, OsNotice } from '#/components/os';
import {
  contextIssue,
  formatScopeTime,
  scopeExpiry,
} from '#/views/app/permission/role/scope-time';
import { moveScopeName } from '#/views/app/personnel-move/scope-name';
import { validRows } from '#/views/app/workbench/state';

// 接口类型由客户端接入任务统一导出，这里只消费响应中的单条范围。
type ScopeRow = NonNullable<HcmPersonalScopes['items']>[number];

defineOptions({ name: 'HcmPersonalScopes' });
const props = defineProps<{
  bookId?: string;
  /** 卡片标题。单独成页时写账套名，不和页面标题重复。 */
  heading?: string;
  rechecking?: boolean;
  timeZone?: string;
}>();
const emit = defineEmits<{
  checked: [count: number];
  expiry: [event: { bookId: string; generation: number }];
  failed: [];
  lost: [reason: 'changed'];
}>();
const managed = Boolean(getCurrentInstance()?.vnode.props?.onExpiry);
const expanded = ref(false);
// 仅对同一轮异常响应自动重试一次。
let invalidRetried = Boolean(props.rechecking);
const timeZoneIssue = ref(false);
const MAX_TIMER_DELAY = 2_147_483_647;
const changed = ref(false);
const { mine } = useHcmAllocations();
// 当前已核验的范围行。
const rows = ref<ScopeRow[]>([]);
defineExpose({ snapshot: rows });
const context = shallowRef<HcmPersonalScopes['context']>();
// 服务端十进制字符串总数，避免大整数精度损失。
const total = ref('0');
const loading = ref(true);
const failed = ref(false);
// 工作台按挂载代次合并重读。
let inFlight = false;
let requestVersion = 0;
let expiryTimer: number | undefined;
// 三区共同依赖的截止独立于本人范围的请求代次。
let expiryDeadline: number | undefined;

let firstActivation = true;
let active = true;

/** 清理当前截止计时器。 */
function clearExpiryTimer() {
  if (expiryTimer !== undefined) window.clearTimeout(expiryTimer);
  expiryTimer = undefined;
  expiryDeadline = undefined;
}

/** 开始新代次查询，并立即移除旧范围及旧状态。 */
function beginRequest(): number {
  // 工作台其他分区仍持有旧详情，局部刷新不能解除到期保护。
  if (!managed) clearExpiryTimer();
  expanded.value = false;
  timeZoneIssue.value = false;
  changed.value = false;
  requestVersion += 1;
  rows.value = [];
  context.value = undefined;
  total.value = '0';
  failed.value = false;
  loading.value = true;
  return requestVersion;
}

/** 只有当前活动页面的最新请求可以写回。 */
function isCurrent(version: number): boolean {
  return active && version === requestVersion;
}

// 先清空旧行，再由父层重挂三区。独立入口没有父层时才自行重核。
function expireScopes(retry = true) {
  const bookId = props.bookId || context.value?.bookId;
  // 异常后不再重挂时，其他分区的原截止仍有效。
  if (!managed || retry) clearExpiryTimer();
  rows.value = [];
  total.value = '0';
  expanded.value = false;
  inFlight = false;
  if (bookId && (!managed || retry))
    emit('expiry', { bookId, generation: requestVersion });
  // 父组件完成重挂前，迟到的局部回包也不得写回。
  if (managed) requestVersion += 1;
  if (!retry) applyFailure(new Error('授权时间无法核实'));
  else if (managed) {
    loading.value = true;
  } else {
    void refresh();
  }
}

// 长等待分段调度，回调延迟时扣除实际经过的时间。
function scheduleExpiry(deadline: number, remaining: number) {
  const delay = Math.min(remaining, MAX_TIMER_DELAY);
  const timer = window.setTimeout(() => {
    if (!active || expiryTimer !== timer) return;
    const left = Math.min(remaining - delay, deadline - performance.now());
    if (left > 0) scheduleExpiry(deadline, left);
    else expireScopes();
  }, delay);
  expiryTimer = timer;
  expiryDeadline = deadline;
}

// 重挂后时区仍有冲突时仅提示，不循环重挂。
function invalidExpiry() {
  const retry = !invalidRetried && !(timeZoneIssue.value && props.rechecking);
  invalidRetried = true;
  expireScopes(retry);
}

// 读取开始至收包的等待也计入有效期，局部读取只可提前清场。
function armExpiryTimer(started = performance.now()) {
  if (!context.value && (!props.bookId || rows.value.length === 0)) return;
  const schedule = scopeExpiry(rows.value, context.value);
  if (timeZoneIssue.value || schedule.invalid || schedule.delay === 0)
    return invalidExpiry();
  if (schedule.delay === undefined) return;
  const deadline = started + schedule.delay;
  const remaining = Math.floor(deadline - performance.now());
  if (remaining <= 0) return invalidExpiry();
  invalidRetried = false;
  if (expiryDeadline !== undefined && expiryDeadline <= deadline) return;
  clearExpiryTimer();
  scheduleExpiry(deadline, remaining);
}

// 只接受同一账套本次已获权的时区来源。
function mismatched(data: HcmPersonalScopes) {
  const context = data.context;
  if (props.bookId && context?.bookId !== props.bookId) return true;
  if (props.timeZone !== undefined && context?.timeZone !== props.timeZone)
    return true;
  return Boolean(contextIssue(context));
}

// 当前账与回读上下文必须一致，不能从另一账借用时区。
function validate(data: HcmPersonalScopes) {
  if (
    !data ||
    typeof data !== 'object' ||
    Array.isArray(data) ||
    !validRows(data.items, data.total)
  )
    return false;
  return !data.items?.some((row) => !row?.itemId || !row.objectId);
}
/** 应用最新成功响应，并按新范围重建截止计时器。 */
function applySuccess(data: HcmPersonalScopes, started: number) {
  const items = data.items ?? [];
  if (!validate(data)) return applyFailure(new Error('invalid total'));
  rows.value = items;
  context.value = data.context;
  total.value = data.total ?? `${items.length}`;
  failed.value = false;
  loading.value = false;
  timeZoneIssue.value =
    Boolean(data.context || (items.length > 0 && props.bookId)) &&
    mismatched(data);
  const version = requestVersion;
  armExpiryTimer(started);
  if (version === requestVersion && !failed.value && !loading.value)
    emit('checked', items.length);
}

/** 清空失败请求的旧状态，资格变化由父层持续承接。 */
function applyFailure(error: unknown) {
  rows.value = [];
  context.value = undefined;
  total.value = '0';
  failed.value = true;
  loading.value = false;
  if (!managed) clearExpiryTimer();
  changed.value = Number((error as { code?: number })?.code) === 403;
  if (changed.value) emit('lost', 'changed');
  else emit('failed');
}

/** 从统一 API composable 读取当前人员的有效数据边界。 */
async function refresh() {
  if (managed && inFlight) return;
  inFlight = true;
  const version = beginRequest();
  const started = performance.now();
  try {
    const data = await mine.mutateAsync();
    if (isCurrent(version)) applySuccess(data, started);
  } catch (error) {
    console.error(
      '读取本人数据范围失败',
      Number((error as { code?: number })?.code) || 'offline',
    );
    if (isCurrent(version)) applyFailure(error);
  } finally {
    if (version === requestVersion) inFlight = false;
  }
}

/** 失活时作废旧请求并清场，重新激活必须获取新范围。 */
function deactivate() {
  active = false;
  inFlight = false;
  expanded.value = false;
  timeZoneIssue.value = false;
  changed.value = false;
  requestVersion += 1;
  rows.value = [];
  context.value = undefined;
  total.value = '0';
  failed.value = false;
  loading.value = false;
  clearExpiryTimer();
}

let focusPending = false;
// 隐藏时立即失效，重新可见时只读一次。
function visibility() {
  if (!active) return;
  if (document.hidden) {
    focusPending = false;
    inFlight = false;
    clearExpiryTimer();
    beginRequest();
  } else handleFocus();
}
/** 仅活动页面响应窗口焦点。 */
function handleFocus() {
  // 旧版无账套入口保留并发替代行为，工作台在途请求只读一次。
  if (!active || document.hidden || focusPending || (managed && inFlight))
    return;
  focusPending = true;
  void refresh().finally(() => {
    focusPending = false;
  });
}

/** 同次响应内仅按稳定键唯一补名，不用内部标识充当普通名称。 */
function displayName(
  row: ScopeRow,
  nameKey: 'itemName' | 'objectName' | 'roleName',
): string {
  // 仅人事执行事项的缺省名称需要翻译，自定义名称仍取授权结果。
  if (nameKey === 'itemName') {
    const key = moveScopeName(row.itemId, row.itemName);
    if (key) return $t(`personnelMove.${key}`);
  }
  if (row[nameKey]) return row[nameKey];
  // 同次、同角色、同事项、同对象才可补名，缺任一键时保留待核对。
  if (!row.itemId || !row.objectId || !row.roleId)
    return $t('hcm.personal.pending');
  const names = new Set(
    rows.value
      .filter(
        (candidate) =>
          candidate.roleId === row.roleId &&
          candidate.itemId === row.itemId &&
          candidate.objectId === row.objectId &&
          candidate[nameKey],
      )
      .map((candidate) => candidate[nameKey]),
  );
  const unique = names.values().next().value;
  return names.size === 1 && unique ? unique : $t('hcm.personal.pending');
}

/** 当前有效截止只按同次账套上下文显示。 */
function untilLabel(row: ScopeRow): string {
  if (!row.until) return $t('os.none');
  return (
    formatScopeTime(row.until, context.value) || $t('hcm.personal.pending')
  );
}

/** 为每行生成稳定且唯一的数据层渲染键。 */
function rowKey(row: ScopeRow, index: number): string {
  return [row.roleId, row.itemId, row.objectId, index].join(':');
}

onMounted(() => {
  active = true;
  document.addEventListener('visibilitychange', visibility);
  window.addEventListener('focus', handleFocus);
  void refresh();
});

onActivated(() => {
  active = true;
  if (firstActivation) {
    firstActivation = false;
    return;
  }
  void refresh();
});

// 晚到的第二时区与原结果冲突时，先撤回已显示的时刻。
watch([() => props.bookId, () => props.timeZone], ([bookId], [priorBook]) => {
  if (!active) return;
  // 同实例切账时，即使旧请求尚未完成，也要先使其失效。
  if (bookId !== priorBook) {
    clearExpiryTimer();
    invalidRetried = false;
    inFlight = false;
    void refresh();
    return;
  }
  if (loading.value || !context.value) return;
  timeZoneIssue.value = mismatched({
    context: context.value,
  } as HcmPersonalScopes);
  if (timeZoneIssue.value) armExpiryTimer();
});
onDeactivated(deactivate);

onBeforeUnmount(() => {
  deactivate();
  document.removeEventListener('visibilitychange', visibility);
  window.removeEventListener('focus', handleFocus);
  rows.value = [];
});
</script>

<template>
  <OsCard aria-live="polite" :title="heading || $t('hcm.personal.title')">
    <template #extra>
      <a-button
        :loading="loading"
        data-personal="refresh"
        data-testid="personal-refresh"
        size="small"
        @click="refresh"
      >
        {{ $t('hcm.personal.refresh') }}
      </a-button>
    </template>
    <p v-if="!loading && !failed" class="scope-note" data-personal="count">
      {{ $t('hcm.personal.count') }}
      <span class="scope-total">{{ total }}</span>
    </p>
    <p class="scope-note">{{ $t('hcm.personal.note') }}</p>
    <OsNotice v-if="timeZoneIssue" class="scope-issue" kind="bad">
      {{ $t('hcm.personal.timeZone') }}
    </OsNotice>
    <!-- 读取中、没读到、没有范围是三种说法。 -->
    <p v-if="loading" class="scope-note" role="status">
      {{ $t('hcm.personal.loading') }}
    </p>
    <OsNotice v-else-if="failed" class="scope-issue" kind="bad">
      {{ $t(changed ? 'hcm.personal.changed' : 'hcm.personal.failed') }}
    </OsNotice>
    <p v-else-if="rows.length === 0" class="scope-empty">
      {{ $t('hcm.personal.empty') }}
    </p>

    <ul v-else class="scope-list">
      <li
        v-for="(row, index) in expanded ? rows : rows.slice(0, 1)"
        :key="rowKey(row, index)"
        data-personal="row"
      >
        <!-- 角色、事项、对象各一行，窄栏里不挤在一起。 -->
        <h3>{{ displayName(row, 'roleName') }}</h3>
        <p>{{ displayName(row, 'itemName') }}</p>
        <p>{{ displayName(row, 'objectName') }}</p>
        <dl>
          <div v-if="row.group">
            <dt>{{ $t('hcm.personal.group') }}</dt>
            <dd>{{ row.group }}</dd>
          </div>
          <div v-if="row.dateFrom || row.dateTo">
            <dt>{{ $t('hcm.personal.dates') }}</dt>
            <dd>
              {{ row.dateFrom || $t('os.none') }} –
              {{ row.dateTo || $t('os.none') }}
            </dd>
          </div>
          <div>
            <dt>{{ $t('hcm.personal.until') }}</dt>
            <dd data-personal="until">{{ untilLabel(row) }}</dd>
          </div>
        </dl>
      </li>
    </ul>
    <a-button
      v-if="rows.length > 1"
      :aria-expanded="expanded"
      data-testid="personal-expand"
      @click="expanded = !expanded"
    >
      {{ $t(expanded ? 'hcm.personal.fold' : 'hcm.personal.expand') }}
    </a-button>
  </OsCard>
</template>
<style scoped>
.scope-note {
  margin: 0 0 var(--os-s2);
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.scope-total {
  margin-left: var(--os-s2);
  font-variant-numeric: tabular-nums;
  color: var(--os-ink);
}

.scope-issue {
  margin-bottom: var(--os-s2);
}

.scope-empty {
  margin: var(--os-s2) 0;
}

.scope-list {
  padding: 0;
  margin: 0;
  list-style: none;
}

.scope-list li {
  padding: var(--os-s3) 0;
  border-top: var(--os-bw) solid var(--os-line);
}

.scope-list h3 {
  margin: 0;
  font-weight: var(--os-w-medium);
}

.scope-list p {
  margin: 0;
  color: var(--os-ink-2);
}

/* 宽的时候几项并排，窄栏里自动换行。 */
.scope-list dl {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 240px), 1fr));
  gap: var(--os-s2) var(--os-s4);
  margin: var(--os-s2) 0 0;
  font-size: var(--os-t-sm);
}

.scope-list dt {
  color: var(--os-ink-2);
}

.scope-list dd {
  margin: 0;
  overflow-wrap: anywhere;
}
</style>
