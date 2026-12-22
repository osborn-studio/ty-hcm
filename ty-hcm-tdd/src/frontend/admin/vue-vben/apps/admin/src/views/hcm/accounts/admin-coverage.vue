<script lang="ts" setup>
// 管理交接在受保护的独立入口办理。列表显示预警，详情只办理当前账号。
import type {
  HcmAdminConfirm,
  HcmAdminImpact,
  HcmAdminInput,
  HcmAdminStatus,
} from '#/api';

import { onBeforeUnmount, onMounted, ref, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import { useHcmAdministration } from '#/api';

import { localTime } from '../allocations/scope-form';

const props = defineProps<{ userId?: number }>();
const emit = defineEmits<{ denied: []; released: []; saved: [] }>();
const api = useHcmAdministration();
const view = shallowRef<HcmAdminStatus>();
const action = ref('');
const reason = ref('');
const from = ref('');
const until = ref('');
const failure = ref('');
const pending = ref(false);
const review = shallowRef<{
  command: HcmAdminConfirm;
  expires: number;
  impact: HcmAdminImpact;
}>();
let active = true;
let timer: ReturnType<typeof setTimeout> | undefined;

// 显示本机时间和偏移，方便区分账套及本地操作时刻。
function date(value?: string) {
  if (!value) return '—';
  return new Date(value).toLocaleString(undefined, {
    dateStyle: 'medium',
    timeStyle: 'long',
  });
}
// 打开独立草稿。默认截止精确沿用原上限，不能因界面截秒留下空档。
function edit(mode = '') {
  review.value = undefined;
  action.value = mode;
  reason.value = '';
  from.value = '';
  until.value = mode === 'ADD' ? localTime(view.value?.ceilingUntil) : '';
  failure.value = '';
}
// 达到管理期限时重新查询，不能沿用旧身份的入口。
function watchExpiry() {
  clearTimeout(timer);
  if (!view.value?.actorUntil || props.userId) return;
  const wait = Math.max(
    1000,
    Date.parse(view.value.actorUntil) - Date.now() + 50,
  );
  timer = setTimeout(() => void read(), Math.min(wait, 2_147_483_647));
}
// 仅展示当前账套本次所选账号的管理状态。
function matches(data: HcmAdminStatus) {
  return (
    (data.userId ?? 0) === (props.userId ?? 0) &&
    data.guardVersion &&
    data.bookName
  );
}
// 每次打开详情均重读当前受保护角色及其时间线。
async function read() {
  if (pending.value) return;
  pending.value = true;
  edit();
  view.value = undefined;
  try {
    const data = await api.read(props.userId ?? 0);
    if (!active) return;
    if (!matches(data)) {
      failure.value = 'failed';
      return;
    }
    view.value = data;
    watchExpiry();
  } catch (error) {
    handle(error, 'read');
  } finally {
    pending.value = false;
  }
}
// 明确失权后立即移除管理资料。
function denied(stage: string) {
  edit();
  view.value = undefined;
  failure.value = 'denied';
  if (stage === 'read') emit('denied');
}
// 服务端拒绝同人增权时只清除本申请，管理状态接口明确失权时移除页面。
function handle(error: unknown, stage: string) {
  if (!active) return;
  const { code, reason: key } = (error ?? {}) as {
    code?: number;
    reason?: string;
  };
  if (code === 403 || code === 401) {
    denied(stage);
    return;
  }
  if (key === 'ADMIN_GAP') {
    review.value = undefined;
    failure.value = 'gapError';
    return;
  }
  if (code === 400 || code === 409 || code === 404) {
    review.value = undefined;
    failure.value = code === 400 ? 'timeError' : 'stale';
    return;
  }
  failure.value = stage === 'change' ? 'retry' : 'failed';
}
// 当前页面按本地时刻输入。留空起点使用服务端确认时刻。
function windowFor(v: HcmAdminStatus) {
  const now = Date.now();
  const start = from.value ? Date.parse(from.value) : now;
  if (!Number.isFinite(start) || start < now) return;
  const time = from.value ? new Date(start).toISOString() : undefined;
  if (action.value !== 'ADD') return { from: time, until: undefined };
  const end =
    until.value === localTime(v.ceilingUntil) ? v.ceilingUntil : until.value;
  if (
    !v.ceilingUntil ||
    !end ||
    !(Date.parse(end) > start) ||
    Date.parse(end) > Date.parse(v.ceilingUntil)
  )
    return;
  return {
    from: time,
    until: end === v.ceilingUntil ? end : new Date(end).toISOString(),
  };
}
// 不向服务端发送未获准的动作或空白理由。
function validIntent(v: HcmAdminStatus) {
  return (
    v.actions?.includes(action.value) &&
    reason.value.trim() &&
    reason.value.length <= 500
  );
}
// 从所选账号及当前可办理动作构造意图，不能让页面提交其他范围。
function input(v: HcmAdminStatus): HcmAdminInput | undefined {
  failure.value = 'invalid';
  if (!props.userId || !validIntent(v)) return;
  const times = windowFor(v);
  if (!times) {
    failure.value = 'timeError';
    return;
  }
  failure.value = '';
  return {
    ...times,
    reason: reason.value.trim(),
    userId: props.userId,
    action: action.value,
    guardVersion: v.guardVersion,
    requestKey: crypto.randomUUID(),
  };
}
// 回执必须仍指向同一人、同一账套及预览时的版本。
function sameTarget(v: HcmAdminStatus, impact: HcmAdminImpact) {
  return (
    impact.guardVersion === v.guardVersion &&
    impact.username === v.username &&
    impact.bookName === v.bookName &&
    impact.personKey === v.personKey
  );
}
// 票据与原动作、版本、人员及账套须一致，复核时不可修改。
function freeze(
  v: HcmAdminStatus,
  data: HcmAdminInput,
  impact: HcmAdminImpact,
) {
  if (
    !impact.ticket ||
    impact.action !== data.action ||
    !sameTarget(v, impact)
  ) {
    failure.value = 'stale';
    return;
  }
  const { action, userId, requestKey } = data;
  const command = { action, userId, requestKey, ticket: impact.ticket };
  review.value = {
    impact,
    expires: Date.now() + 600_000,
    command: Object.freeze(command),
  };
}
// 明确预览不产生已受理的申请。
async function preview() {
  const v = view.value;
  if (!v || pending.value) return;
  const data = input(v);
  if (!data) return;
  pending.value = true;
  try {
    const impact = await api.preview(data);
    if (active) freeze(v, data, impact);
  } catch (error) {
    handle(error, 'preview');
  } finally {
    pending.value = false;
  }
}
// 到期的预览需要重新办理。
function currentReview() {
  const r = review.value;
  if (!r || Date.now() < r.expires) return r;
  review.value = undefined;
  failure.value = 'stale';
}
// 只有受理成功后才通知列表回查，已交出本人管理权则退出当前会话。
async function confirm() {
  if (pending.value) return;
  const r = currentReview();
  if (!r) return;
  pending.value = true;
  try {
    const saved = await api.change(r.command);
    if (!active) return;
    if (saved.action !== r.command.action || !saved.guardVersion) {
      failure.value = 'retry';
      return;
    }
    edit();
    if (saved.released) emit('released');
    else emit('saved');
  } catch (error) {
    handle(error, 'change');
  } finally {
    pending.value = false;
  }
}
onMounted(read);
onBeforeUnmount(() => {
  active = false;
  clearTimeout(timer);
});
</script>
<template>
  <section
    class="bg-card mb-3 space-y-3 rounded-lg border p-4 text-sm"
    :class="{ 'mt-4': userId }"
    data-admin="coverage"
  >
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="font-medium">
        {{ $t(userId ? 'hcm.admin.member' : 'hcm.admin.title') }}
        <span v-if="view"> · {{ view.bookName }}</span>
      </div>
      <a-button
        v-if="!action || failure === 'stale'"
        type="link"
        size="small"
        :disabled="pending"
        data-admin="refresh"
        @click="read"
      >
        {{ $t('hcm.account.refresh') }}
      </a-button>
    </div>
    <p v-if="failure" role="alert" class="text-destructive">
      {{ $t(`hcm.admin.${failure}`) }}
    </p>
    <template v-if="view">
      <div v-if="!userId" class="flex flex-wrap gap-x-6 gap-y-1 tabular-nums">
        <p>{{ $t('hcm.admin.actorUntil') }} {{ date(view.actorUntil) }}</p>
        <p
          v-if="view.gapAt"
          class="font-medium text-amber-700 dark:text-amber-400"
        >
          {{ $t('hcm.admin.gap') }} {{ date(view.gapAt) }}
        </p>
      </div>
      <template v-else>
        <p v-if="view.personName" class="font-medium">
          {{ view.personName }} · {{ view.personKey }}
        </p>
        <div v-for="w in view.windows" :key="w.until" class="tabular-nums">
          {{ w.from ? date(w.from) : $t('hcm.admin.active') }} —
          {{ date(w.until) }}
        </div>
        <p v-if="view.self" class="text-muted-foreground">
          {{ $t('hcm.admin.self') }}
        </p>
        <p v-else-if="!view.actions?.length" class="text-muted-foreground">
          {{ $t('hcm.admin.ineligible') }}
        </p>
        <div v-else-if="!action" class="flex flex-wrap gap-2">
          <a-button
            v-for="kind in view.actions"
            :key="kind"
            :data-admin="kind"
            :danger="kind === 'REMOVE'"
            :disabled="pending"
            @click="edit(kind)"
          >
            {{ $t(`hcm.admin.${kind}`) }}
          </a-button>
        </div>
        <template v-if="action">
          <p class="bg-muted rounded-md p-3">
            {{ $t(`hcm.admin.${action}`) }} ·
            {{ $t(`hcm.admin.help${action}`) }}
          </p>
          <div v-if="review" class="space-y-2 break-words">
            <p>
              {{ view.username }} ·
              {{ review.impact.personName || review.impact.personKey }}
            </p>
            <p>
              {{ $t('hcm.admin.from') }}
              {{
                review.impact.from
                  ? date(review.impact.from)
                  : $t('hcm.scope.now')
              }}
            </p>
            <p v-if="review.impact.until">
              {{ $t('hcm.admin.until') }} {{ date(review.impact.until) }}
            </p>
            <p>
              {{ $t('hcm.admin.gapBefore') }}
              {{ date(review.impact.gapBefore) }}
            </p>
            <p>
              {{ $t('hcm.admin.gapAfter') }} {{ date(review.impact.gapAfter) }}
            </p>
            <p>{{ $t('hcm.account.reason') }} · {{ reason }}</p>
          </div>
          <div v-else class="space-y-3">
            <label class="block">
              <span>{{ $t('hcm.admin.from') }}</span>
              <small class="ml-1">{{ $t('hcm.scope.optional') }}</small>
              <input
                v-model="from"
                type="datetime-local"
                class="bg-background mt-1 w-full rounded-md border p-2"
                data-admin="from"
                step="1"
                :disabled="pending"
              />
            </label>
            <label v-if="action === 'ADD'" class="block">
              <span>{{ $t('hcm.admin.until') }} *</span>
              <input
                v-model="until"
                type="datetime-local"
                class="bg-background mt-1 w-full rounded-md border p-2"
                data-admin="until"
                step="1"
                :disabled="pending"
              />
              <small class="text-muted-foreground block text-xs">
                {{ $t('hcm.admin.limit') }} {{ date(view.ceilingUntil) }}
              </small>
            </label>
            <label class="block">
              <span>{{ $t('hcm.account.reason') }} *</span>
              <textarea
                v-model="reason"
                class="bg-background mt-1 w-full rounded-md border p-2"
                data-admin="reason"
                rows="2"
                maxlength="500"
                :disabled="pending"
              ></textarea>
            </label>
          </div>
          <div class="flex justify-end gap-2">
            <a-button data-admin="cancel" :disabled="pending" @click="edit()">
              {{ $t('hcm.scope.cancel') }}
            </a-button>
            <a-button
              v-if="review"
              type="primary"
              data-admin="confirm"
              :loading="pending"
              @click="confirm"
            >
              {{ $t('hcm.admin.confirm') }}
            </a-button>
            <a-button
              v-else
              type="primary"
              data-admin="preview"
              :loading="pending"
              :disabled="failure === 'stale'"
              @click="preview"
            >
              {{ $t('hcm.account.preview') }}
            </a-button>
          </div>
        </template>
      </template>
    </template>
  </section>
</template>
