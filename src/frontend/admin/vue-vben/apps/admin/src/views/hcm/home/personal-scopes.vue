<script lang="ts" setup>
// 本人数据范围只读组件，主控负责把它接入工作台。
import type { HcmPersonalScopes } from '#/api';

import {
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  onMounted,
  ref,
} from 'vue';

import { $t } from '@vben/locales';

import { useHcmAllocations } from '#/api';

// 接口类型由客户端接入任务统一导出，这里只消费响应中的单条范围。
type ScopeRow = NonNullable<HcmPersonalScopes['items']>[number];

defineOptions({ name: 'HcmPersonalScopes' });

// 原生计时器的单次延迟上限，超长期授权需要分段等待。
const MAX_TIMER_DELAY = 2_147_483_647;

const { mine } = useHcmAllocations();
// 当前已核验的范围行。
const rows = ref<ScopeRow[]>([]);
// 服务端十进制字符串总数，避免大整数精度损失。
const total = ref('0');
// 首帧即进入加载状态，挂载后由实际请求维护该状态。
const loading = ref(true);
// 当前请求是否读取失败。
const failed = ref(false);
// 请求代次用于拒绝并发及旧实例的迟到响应。
let requestVersion = 0;
// 截止计时器及其对应时点。
let expiryTimer: number | undefined;
let expiryAt = 0;
// KeepAlive 首次激活与 onMounted 同时发生，首次只查询一次。
let firstActivation = true;
// 页面失活后忽略焦点事件和迟到响应。
let active = true;

/** 清理当前截止计时器。 */
function clearExpiryTimer() {
  if (expiryTimer !== undefined) window.clearTimeout(expiryTimer);
  expiryTimer = undefined;
  expiryAt = 0;
}

/** 开始新代次查询，并立即移除旧范围及旧状态。 */
function beginRequest(): number {
  clearExpiryTimer();
  requestVersion += 1;
  rows.value = [];
  total.value = '0';
  failed.value = false;
  loading.value = true;
  return requestVersion;
}

/** 只有当前活动页面的最新请求可以写回。 */
function isCurrent(version: number): boolean {
  return active && version === requestVersion;
}

/** 找到所有有效未来截止中的最早时点。 */
function findNextExpiry(): number {
  const now = Date.now();
  const times = rows.value
    .map((row) => Date.parse(row.until || ''))
    .filter((time) => Number.isFinite(time) && time > now);
  return times.length > 0 ? Math.min(...times) : 0;
}

/** 到点后重新查询，超长期授权则继续分段等待。 */
function handleExpiry() {
  if (!active) return;
  if (Date.now() < expiryAt) {
    armExpiryTimer();
    return;
  }
  void refresh();
}

/** 按最早截止设置唯一计时器。 */
function armExpiryTimer() {
  clearExpiryTimer();
  expiryAt = findNextExpiry();
  if (!expiryAt) return;
  const delay = Math.min(expiryAt - Date.now(), MAX_TIMER_DELAY);
  expiryTimer = window.setTimeout(handleExpiry, delay);
}

/** 应用最新成功响应，并按新范围重建截止计时器。 */
function applySuccess(data: HcmPersonalScopes) {
  rows.value = data.items ?? [];
  total.value = data.total ?? `${rows.value.length}`;
  failed.value = false;
  loading.value = false;
  armExpiryTimer();
}

/** 清空失败请求的旧状态，错误提示仍保留刷新入口。 */
function applyFailure() {
  rows.value = [];
  total.value = '0';
  failed.value = true;
  loading.value = false;
  clearExpiryTimer();
}

/** 从统一 API composable 读取当前人员的有效数据边界。 */
async function refresh() {
  const version = beginRequest();
  try {
    const data = await mine.mutateAsync();
    if (isCurrent(version)) applySuccess(data);
  } catch (error) {
    console.error('读取本人数据范围失败', error);
    if (isCurrent(version)) applyFailure();
  }
}

/** 失活时作废旧请求并清场，重新激活必须获取新范围。 */
function deactivate() {
  active = false;
  requestVersion += 1;
  rows.value = [];
  total.value = '0';
  failed.value = false;
  loading.value = false;
  clearExpiryTimer();
}

/** 仅活动页面响应窗口焦点。 */
function handleFocus() {
  if (active) void refresh();
}

/** 名称缺省时保留稳定标识，均缺省使用普通占位符。 */
function displayName(name?: string, id?: string): string {
  return name || id || '—';
}

/** 为每行生成稳定且唯一的渲染键。 */
function rowKey(row: ScopeRow, index: number): string {
  return [row.roleId, row.itemId, row.objectId, index].join(':');
}

onMounted(() => {
  active = true;
  window.addEventListener('focus', handleFocus);
  void refresh();
});

onActivated(() => {
  active = true;
  // 首次激活已由挂载钩子查询，后续激活均需重查。
  if (firstActivation) {
    firstActivation = false;
    return;
  }
  void refresh();
});

onDeactivated(deactivate);

onBeforeUnmount(() => {
  deactivate();
  window.removeEventListener('focus', handleFocus);
  rows.value = [];
});
</script>

<template>
  <section class="bg-card rounded-lg border p-4" aria-live="polite">
    <header class="mb-4 flex flex-wrap items-start justify-between gap-3">
      <div>
        <h2 class="text-lg font-semibold">{{ $t('hcm.personal.title') }}</h2>
        <p class="text-muted-foreground mt-1 text-sm" data-personal="count">
          {{ $t('hcm.personal.count') }}
          <span class="ml-2 font-medium tabular-nums">{{ total }}</span>
        </p>
      </div>
      <a-button :loading="loading" data-personal="refresh" @click="refresh">
        {{ $t('hcm.personal.refresh') }}
      </a-button>
    </header>

    <p class="text-muted-foreground mb-4 text-sm">
      {{ $t('hcm.personal.note') }}
    </p>
    <p v-if="loading" class="text-muted-foreground" role="status">
      {{ $t('hcm.personal.loading') }}
    </p>
    <a-alert
      v-else-if="failed"
      :message="$t('hcm.personal.failed')"
      show-icon
      type="error"
    />
    <a-empty
      v-else-if="rows.length === 0"
      :description="$t('hcm.personal.empty')"
    />

    <ul v-else class="grid gap-3">
      <li
        v-for="(row, index) in rows"
        :key="rowKey(row, index)"
        class="rounded-md border p-4"
        data-personal="row"
      >
        <div class="grid gap-4 md:grid-cols-3">
          <section>
            <h3 class="font-medium">
              {{ displayName(row.roleName, row.roleId) }}
            </h3>
            <p
              v-if="row.roleName && row.roleId && row.roleId !== '0'"
              class="text-muted-foreground text-sm"
            >
              {{ row.roleId }}
            </p>
          </section>
          <section>
            <h3 class="font-medium">
              {{ displayName(row.itemName, row.itemId) }}
            </h3>
            <p
              v-if="row.itemName && row.itemId"
              class="text-muted-foreground text-sm"
            >
              {{ row.itemId }}
            </p>
          </section>
          <section>
            <h3 class="font-medium">
              {{ displayName(row.objectName, row.objectId) }}
            </h3>
            <p class="text-muted-foreground text-sm">
              <span v-if="row.objectName && row.objectId">
                {{ row.objectId }} ·
              </span>
              <span v-if="row.kind">{{ row.kind }}</span>
            </p>
          </section>
        </div>
        <dl class="mt-4 grid gap-3 text-sm md:grid-cols-3">
          <div>
            <dt class="text-muted-foreground">{{ $t('hcm.personal.key') }}</dt>
            <dd class="break-all">{{ row.key || '—' }}</dd>
          </div>
          <div>
            <dt class="text-muted-foreground">
              {{ $t('hcm.personal.group') }}
            </dt>
            <dd class="break-all">{{ row.group || '—' }}</dd>
          </div>
          <div>
            <dt class="text-muted-foreground">
              {{ $t('hcm.personal.until') }}
            </dt>
            <dd class="break-all">{{ row.until || '—' }}</dd>
          </div>
        </dl>
      </li>
    </ul>
  </section>
</template>
