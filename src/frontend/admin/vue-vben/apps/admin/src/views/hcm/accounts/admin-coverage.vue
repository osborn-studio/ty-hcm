<script lang="ts" setup>
// 管理交接在受保护的独立入口办理。列表显示预警，详情只办理当前账号。
import type {
  HcmAdminConfirm,
  HcmAdminImpact,
  HcmAdminInput,
  HcmAdminStatus,
} from '#/api';

import { computed, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import { useHcmAdministration } from '#/api';
import { OsCard, OsChange, OsFacts, OsNotice, OsState } from '#/components/os';

import GrantFacts from '../../app/access/grant-facts.vue';
import MomentText from '../allocations/moment-text.vue';
import { localTime } from '../allocations/scope-form';
import { momentText } from '../allocations/show';
import { adminChanges, gapText } from './admin-display';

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

// 标题写明是谁的管理权限和哪个账套。
const heading = computed(() => {
  const name = $t(props.userId ? 'hcm.admin.member' : 'hcm.admin.title');
  return view.value ? `${name} · ${view.value.bookName}` : name;
});
// 交接和撤销会收回权限，用留意提醒；增设只是说明。
const taking = computed(() => action.value !== 'ADD');
// 复核时的改前改后和其余资料，都来自服务端预览。
const changes = computed(() => {
  const impact = review.value?.impact;
  return view.value && impact ? adminChanges(view.value, impact) : [];
});
const facts = computed(() => {
  const impact = review.value?.impact;
  if (!impact) return [];
  return [
    {
      key: 'person',
      label: $t('hcm.scope.member'),
      value: `${view.value?.username} · ${impact.personName || impact.personKey}`,
    },
    {
      key: 'gapBefore',
      label: $t('hcm.admin.gapBefore'),
      value: gapText(impact.gapBefore),
    },
    {
      key: 'gapAfter',
      label: $t('hcm.admin.gapAfter'),
      value: gapText(impact.gapAfter),
    },
    { key: 'reason', label: $t('hcm.account.reason'), value: reason.value },
  ];
});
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
  <OsCard
    :title="heading"
    class="admin-coverage"
    :class="{ 'admin-coverage-member': userId }"
    data-admin="coverage"
  >
    <template #extra>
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
    </template>

    <!-- 读取中、没有权限、没读到分开写，都不留旧内容。 -->
    <OsState v-if="!view && pending" kind="loading" />
    <OsState
      v-else-if="!view && failure === 'denied'"
      kind="denied"
      :title="$t('hcm.admin.denied')"
    />
    <OsState
      v-else-if="!view && failure"
      kind="failed"
      :title="heading"
      @retry="read"
    />
    <div v-else-if="view" class="admin-body">
      <OsNotice v-if="failure" kind="bad">
        {{ $t(`hcm.admin.${failure}`) }}
      </OsNotice>

      <!-- 列表页写自己的管理权限和无人接替的时刻。 -->
      <template v-if="!userId">
        <GrantFacts
          :can="$t('osAccess.hcm.adminCan')"
          :until="momentText(view.actorUntil)"
          :who="view.bookName"
        />
        <OsNotice v-if="view.gapAt" kind="warn">
          {{
            $t('osAccess.hcm.adminGapNote', { time: momentText(view.gapAt) })
          }}
        </OsNotice>
      </template>

      <!-- 账号详情写这个账号的每一段管理时间。 -->
      <template v-else>
        <p v-if="view.personName" class="admin-person">
          {{ view.personName }} · {{ view.personKey }}
        </p>
        <p v-if="!view.windows?.length">
          {{ $t('osAccess.hcm.adminNone') }}
        </p>
        <ul
          v-else
          :aria-label="$t('osAccess.hcm.adminWindows')"
          class="admin-windows"
        >
          <li v-for="w in view.windows" :key="w.until" data-admin="window">
            <GrantFacts
              :can="$t('osAccess.hcm.adminCan')"
              :from="momentText(w.from) || $t('osAccess.hcm.adminStarted')"
              :until="momentText(w.until)"
              :who="view.bookName"
            />
          </li>
        </ul>
        <p v-if="view.self">{{ $t('hcm.admin.self') }}</p>
        <p v-else-if="!view.actions?.length">
          {{ $t('hcm.admin.ineligible') }}
        </p>
        <div v-else-if="!action" class="admin-actions">
          <a-button
            v-for="kind in view.actions"
            :key="kind"
            :data-admin="kind"
            :disabled="pending"
            @click="edit(kind)"
          >
            {{ $t(`hcm.admin.${kind}`) }}
          </a-button>
        </div>

        <template v-if="action">
          <!-- 办理前先写清后果，交接还要写明不能自己收回。 -->
          <OsNotice :kind="taking ? 'warn' : 'note'">
            {{ $t(`hcm.admin.${action}`) }} ·
            {{ $t(`hcm.admin.help${action}`) }}
            <template v-if="action === 'HANDOVER'">
              {{ $t('osAccess.hcm.adminHanded') }}
            </template>
          </OsNotice>
          <template v-if="review">
            <OsChange
              :keep="$t('osAccess.hcm.adminKeep')"
              :rows="changes"
              class="admin-change"
            />
            <OsFacts :rows="facts" />
          </template>

          <!-- 起止时间和理由，起点留空即在确认时生效。 -->
          <template v-else>
            <label class="admin-field">
              <span>
                {{ $t('hcm.admin.from') }}
                <small>{{ $t('hcm.scope.optional') }}</small>
              </span>
              <input
                v-model="from"
                type="datetime-local"
                data-admin="from"
                step="1"
                :disabled="pending"
              />
            </label>
            <label v-if="action === 'ADD'" class="admin-field">
              <span>
                {{ $t('hcm.admin.until') }}
                <small>{{ $t('osAccess.hcm.required') }}</small>
              </span>
              <input
                v-model="until"
                type="datetime-local"
                data-admin="until"
                step="1"
                :disabled="pending"
              />
              <small>
                {{ $t('hcm.admin.limit') }}
                <MomentText :value="view.ceilingUntil" />
              </small>
            </label>
            <label class="admin-field">
              <span>
                {{ $t('hcm.account.reason') }}
                <small>{{ $t('osAccess.hcm.required') }}</small>
              </span>
              <textarea
                v-model="reason"
                data-admin="reason"
                rows="2"
                maxlength="500"
                :disabled="pending"
              ></textarea>
            </label>
          </template>

          <!-- 先预览再确认，确认按钮写这次的动作。 -->
          <div class="admin-actions admin-actions-end">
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
              {{ $t(`hcm.admin.${action}`) }}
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
    </div>
  </OsCard>
</template>

<style scoped>
/* 接在账号摘要后面时留一段间距。 */
.admin-coverage-member {
  margin-top: var(--os-s4);
}

.admin-body {
  display: grid;
  gap: var(--os-s4);
  font-size: var(--os-t-md);
  line-height: var(--os-lh);
}

.admin-body p {
  margin: 0;
  color: var(--os-ink-2);
}

.admin-body p.admin-person {
  font-weight: var(--os-w-bold);
  color: var(--os-ink);
}

.admin-windows {
  display: grid;
  gap: var(--os-s3);
  padding: 0;
  margin: 0;
  list-style: none;
}

.admin-windows li {
  padding: var(--os-s2) var(--os-s4);
  background: var(--os-sunken);
  border-radius: var(--os-r-md);
}

/* 几段管理时间各占一行。 */
.admin-change :deep(td) {
  white-space: pre-line;
}

.admin-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
}

.admin-actions-end {
  justify-content: flex-end;
}

.admin-field {
  display: grid;
  gap: var(--os-s1);
}

.admin-field > span {
  font-weight: var(--os-w-medium);
}

.admin-field small {
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-normal);
  color: var(--os-ink-2);
}

/* 原生输入框用统一的边线、底色和高度，手机上字号由变量升到 16px。 */
.admin-field input,
.admin-field textarea {
  width: 100%;
  min-height: var(--os-ctl);
  padding: var(--os-s2) var(--os-s3);
  font-size: var(--os-t-md);
  color: var(--os-ink);
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);
}
</style>
