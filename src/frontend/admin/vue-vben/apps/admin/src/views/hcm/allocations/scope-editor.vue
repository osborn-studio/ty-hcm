<script lang="ts" setup>
import type { Draft, Operation } from './scope-form';

// 角色上限与个人范围分处不同入口，共用只读预览和申请状态。
import type {
  HcmAccount,
  HcmAllocationImpact,
  HcmAllocationInput,
  HcmAllocationView,
  HcmRole,
} from '#/api';

import { computed, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import { PaginationQuery, useHcmAllocations, useHcmRoles } from '#/api';
import { OsNotice, OsState, OsStatus } from '#/components/os';

import MomentText from './moment-text.vue';
import { currentGrants, removedChoices } from './scope-current';
import ScopeCurrent from './scope-current.vue';
import {
  editScope,
  eligible,
  makeRequest,
  objects,
  reviewScope,
  selectable,
} from './scope-form';
import ScopeReview from './scope-review.vue';
import { joinNames } from './show';

const props = defineProps<{
  /** 成员入口只接收最新账号详情。 */
  account?: Partial<HcmAccount>;
  /** 角色入口只接收所选角色。 */
  role?: Partial<HcmRole>;
}>();
const emit = defineEmits<{
  /** 用户放弃本次编辑。 */
  cancel: [];
  /** 主页面回读当前列表。 */
  saved: [];
}>();
const api = useHcmAllocations();
const roles = useHcmRoles();
// 仅对当前账号和角色保留一个可办理的配置视图。
const roleId = ref(props.role?.id);
const list = ref<{ label: string; value: number }[]>([]);
const loading = ref(false);
const pending = ref(false);
// 提交已受理，仅可重读这份角色配置。旧票据不再使用。
const accepted = ref<number>();
const failure = ref('');
// 申请已存为待核，授权还没有生效。改选角色或重新读取后撤下提示。
const held = ref(false);
const view = shallowRef<HcmAllocationView>();
const form = ref<Draft>();
const revoking = ref(false);
// 失败重试必须引用同一个冻结的请求标识。
const intent = shallowRef<HcmAllocationInput>();
const impact = shallowRef<HcmAllocationImpact>();
const ticket = shallowRef<ReturnType<typeof reviewScope>>();
const subject = computed(() =>
  props.account
    ? [props.account.realname, props.account.username]
        .filter(Boolean)
        .join(' · ')
    : '',
);
const limit = !!props.role;
const mode = computed<Operation>(() => {
  if (limit) return 'LIMIT';
  return revoking.value ? 'REVOKE' : 'ASSIGN';
});
const invalid = computed(() =>
  ['expired', 'invalid', 'stale'].includes(failure.value),
);
let active = true;
let searchVersion = 0;
let readVersion = 0;
/** 选择范围只提供服务端允许的叶级条件。 */
const groups = computed(() =>
  (view.value?.items ?? []).flatMap((item, n) => {
    const selection = form.value?.groups[n];
    if (!selection || (limit && form.value?.index !== n)) return [];
    return [{ item, selection, options: objects(item, limit) }];
  }),
);
// 已选角色但配置还没读回，也没有出错或存为待核。
const reading = computed(
  () => !!roleId.value && !view.value && !failure.value && !held.value,
);
// 办理前先列出现在的授权，撤销时这份清单就是会收回的内容。
const grants = computed(() =>
  view.value ? currentGrants(view.value, form.value?.index) : [],
);
const grantsLabel = computed(() => {
  if (limit) return $t('osAccess.hcm.scopeCurrentLimit');
  return $t(`osAccess.hcm.scope${revoking.value ? 'Revoking' : 'Current'}`);
});
/** 取消勾选后立刻写明保存会收回什么，不等到预览。 */
const removed = computed(() => {
  if (!view.value || !form.value || revoking.value) return '';
  const rows = removedChoices(view.value, form.value);
  if (rows.length === 0) return '';
  const list = joinNames(
    rows.map(({ can, who }) =>
      $t('osAccess.hcm.scopeRemovedItem', { can: can ?? '', who }),
    ),
  );
  return $t('osAccess.hcm.scopeRemoved', { list });
});
/** 返回编辑时销毁票据。 */
function back() {
  ticket.value = undefined;
  intent.value = undefined;
  impact.value = undefined;
  failure.value = '';
}
/** 丢弃旧请求，防止切换角色后串用个人配置。 */
function clear() {
  readVersion++;
  back();
  held.value = false;
  view.value = undefined;
  form.value = undefined;
  revoking.value = false;
}
/** 失权及单条不可见均关闭相应资料，保留其他平台入口。 */
function reject(error: unknown, confirm = false) {
  if (!active) return;
  const rejected = error as { code?: number; reason?: string };
  const code = Number(rejected?.code);
  // 待核不是失败也不是已授权。清空本次配置，不提示重试，也不通知父页面已保存。
  if (confirm && code === 409 && rejected.reason === 'GRANT_HELD') {
    clear();
    roleId.value = props.role?.id;
    held.value = true;
    return;
  }
  if ([401, 403, 404].includes(code)) {
    clear();
    searchVersion++;
    loading.value = false;
    list.value = [];
    failure.value = code === 404 ? 'missing' : 'denied';
    return;
  }
  if (code === 409) failure.value = 'stale';
  else if (code === 400) failure.value = 'invalid';
  else failure.value = confirm ? 'retry' : 'failed';
}
/** 远程搜索已启用的普通角色。 */
async function search(query = '') {
  const current = ++searchVersion;
  loading.value = true;
  try {
    const result = await roles.list.mutateAsync(
      new PaginationQuery({
        formValues: { query },
        paging: { page: 1, pageSize: 100 },
      }),
    );
    if (!active || current !== searchVersion) return;
    list.value = (result.items ?? []).flatMap((r) =>
      eligible(r) && r.id && r.name ? [{ value: r.id, label: r.name }] : [],
    );
  } catch (error) {
    if (current === searchVersion) reject(error);
  } finally {
    if (current === searchVersion) loading.value = false;
  }
}
/** 保存后也从原角色重新读取，旧请求和失效页面不能覆盖新值。 */
async function read(id: number) {
  clear();
  roleId.value = id;
  const version = readVersion;
  const userId = props.account?.id ?? 0;
  try {
    const result = await api.read.mutateAsync({ roleId: id, userId });
    if (!active || version !== readVersion) return;
    applyRead(result, id, userId);
  } catch (error) {
    if (version === readVersion) reject(error);
  }
}
// 回读身份必须与请求一致，受理成功后再通知父页面刷新。
function applyRead(result: HcmAllocationView, id: number, userId: number) {
  if (result.roleId !== id || (result.userId ?? 0) !== userId) {
    failure.value = 'invalid';
    return;
  }
  if (accepted.value === id) {
    accepted.value = undefined;
    emit('saved');
    return;
  }
  view.value = result;
  form.value = editScope(result);
}
/** 改变上限事项后重新显示该事项的原条件。 */
function choose(index: number) {
  if (!view.value || !limit || pending.value) return;
  back();
  form.value = editScope(view.value, index);
}
/** 先在浏览器校验，再提交预览。 */
async function preview() {
  if (pending.value || !form.value || !view.value) return;
  const { input, error } = makeRequest(view.value, form.value, mode.value);
  if (!input) {
    failure.value = error ?? 'invalid';
    return;
  }
  pending.value = true;
  failure.value = '';
  try {
    const result = await api.preview.mutateAsync(input);
    if (active) review(input, result);
  } catch (error) {
    reject(error);
  } finally {
    api.preview.reset?.();
    pending.value = false;
  }
}
/** 核查回传的配置版本与票据。 */
function review(input: HcmAllocationInput, result: HcmAllocationImpact) {
  ticket.value = reviewScope(input, result);
  if (!ticket.value) {
    failure.value = 'invalid';
    return;
  }
  intent.value = input;
  impact.value = result;
}
// 当前预览过期或正在处理时禁止重复提交。
function currentTicket() {
  const approval = ticket.value;
  if (!approval || pending.value || invalid.value) return;
  if (approval.expires > Date.now()) return approval;
  failure.value = 'expired';
}
/** 确认只接受待办理的冻结请求。 */
async function confirm() {
  const approval = currentTicket();
  if (!approval) return;
  pending.value = true;
  failure.value = '';
  try {
    const result = await api.change.mutateAsync(approval.command);
    if (!active) return;
    if (result.action !== approval.command.action || !result.guardVersion) {
      failure.value = 'retry';
      return;
    }
    accepted.value = approval.command.roleId;
    await read(approval.command.roleId!);
  } catch (error) {
    reject(error, true);
  } finally {
    api.change.reset?.();
    pending.value = false;
  }
}
/** 刷新权限不可沿用上轮票据。 */
function refresh() {
  if (accepted.value) {
    void read(accepted.value);
    return;
  }
  clear();
  if (limit && props.role?.id && eligible(props.role)) void read(props.role.id);
  else if (!limit && selectable(props.account)) {
    roleId.value = undefined;
    void search();
  } else failure.value = 'missing';
}
onMounted(refresh);
onBeforeUnmount(() => {
  active = false;
  searchVersion++;
  clear();
});
</script>
<template>
  <section class="scope-editor">
    <!-- 出错时只给重新读取，不留旧内容。 -->
    <OsNotice v-if="failure" kind="bad">
      <span v-if="accepted">{{ $t('hcm.scope.accepted') }} </span>
      {{ $t(`hcm.scope.${failure}`) }}
      <template v-if="!view || invalid" #action>
        <a-button size="small" :disabled="pending" @click="refresh">
          {{ $t('hcm.personal.refresh') }}
        </a-button>
      </template>
    </OsNotice>
    <OsNotice v-if="held" data-scope="held" kind="warn" role="status">
      {{ $t('hcm.scope.held') }}
    </OsNotice>
    <ScopeReview
      v-if="impact && intent"
      :input="intent"
      :impact="impact"
      :pending="pending"
      :invalid="invalid"
      :subject="subject"
      @back="back"
      @confirm="confirm"
      @cancel="emit('cancel')"
    />
    <template v-else>
      <!-- 给谁分配：先写清成员，再选一个已启用的角色。 -->
      <div v-if="subject" class="scope-field">
        <h3>{{ subject }}</h3>
        <a-select
          v-if="!accepted && failure !== 'denied'"
          data-scope="role"
          class="w-full"
          :aria-label="$t('hcm.scope.pickRole')"
          :disabled="pending"
          :loading="loading"
          :value="roleId"
          :placeholder="$t('hcm.scope.pickRole')"
          show-search
          :filter-option="false"
          :options="list"
          @search="search"
          @change="read"
        />
      </div>
      <OsState v-if="reading" kind="loading" />
      <template v-if="view && form">
        <!-- 当前角色、是否已分配，以及这一步的规则。 -->
        <div class="scope-field">
          <div class="scope-head">
            <strong>{{ view.roleName }}</strong>
            <OsStatus v-if="!limit" :kind="view.assigned ? 'good' : 'note'">
              {{
                $t(
                  view.assigned ? 'hcm.scope.assigned' : 'hcm.scope.unassigned',
                )
              }}
            </OsStatus>
            <a-button
              v-if="view.assigned && !limit"
              size="small"
              data-scope="revoke"
              :disabled="pending"
              @click="
                revoking = !revoking;
                failure = '';
              "
            >
              {{ $t(revoking ? 'hcm.scope.back' : 'hcm.scope.REVOKE') }}
            </a-button>
          </div>
          <p v-if="!revoking" class="scope-hint">
            {{ $t(limit ? 'hcm.scope.limitHelp' : 'hcm.scope.memberHelp') }}
          </p>
        </div>
        <OsNotice v-if="revoking" kind="warn">
          {{ $t('hcm.scope.revokeHelp') }}
        </OsNotice>
        <!-- 上限一次只改一项，选中的用蓝底。 -->
        <div
          v-if="limit"
          :aria-label="$t('osAccess.hcm.scopeItems')"
          class="scope-items"
          role="group"
        >
          <button
            v-for="(item, n) in view.items"
            :key="item.id"
            :aria-pressed="form.index === n"
            :data-item="item.id"
            :disabled="pending"
            type="button"
            @click="choose(n)"
          >
            {{ item.name }}
          </button>
        </div>
        <ScopeCurrent
          v-if="grants.length > 0"
          :grants="grants"
          :label="grantsLabel"
        />
        <template v-if="!revoking">
          <!-- 每个事项单独勾选范围，不从其他事项借用。 -->
          <fieldset v-for="g in groups" :key="g.item.id" class="scope-group">
            <legend>{{ g.item.name }}</legend>
            <p v-if="g.options.length === 0" class="scope-hint">
              {{ $t('hcm.scope.noLimit') }}
            </p>
            <template v-else>
              <p class="scope-hint">
                {{
                  $t('osAccess.hcm.scopeChosen', {
                    count: g.selection.ids.length,
                    total: g.options.length,
                  })
                }}
                <template v-if="!limit && g.item.until">
                  · {{ $t('hcm.scope.ceilingUntil') }}
                  <MomentText :value="g.item.until" />
                </template>
              </p>
              <div class="scope-choices">
                <label v-for="o in g.options" :key="o.id" class="scope-choice">
                  <input
                    v-model="g.selection.ids"
                    type="checkbox"
                    :data-choice="`${g.item.id}-${o.id}`"
                    :value="o.id"
                    :disabled="pending"
                  />
                  <span>
                    {{ o.name || $t('osAccess.hcm.unread') }}
                    <small>
                      {{ o.kind }} · {{ o.key }}
                      {{ o.group ? ` / ${o.group}` : '' }}
                    </small>
                  </span>
                </label>
              </div>
            </template>
            <div
              v-if="!limit && g.selection.ids.length > 0"
              class="scope-field"
            >
              <span>{{ $t('hcm.scope.dates') }}</span>
              <div class="scope-choices">
                <a-input
                  type="date"
                  :aria-label="`${g.item.name} ${$t('hcm.scope.dateFrom')}`"
                  :disabled="pending"
                  v-model:value="g.selection.dateFrom"
                />
                <a-input
                  type="date"
                  :aria-label="`${g.item.name} ${$t('hcm.scope.dateTo')}`"
                  :disabled="pending"
                  v-model:value="g.selection.dateTo"
                />
              </div>
            </div>
          </fieldset>
          <p v-if="groups.length === 0" class="scope-hint">
            {{ $t('hcm.scope.noLimit') }}
          </p>
          <!-- 取消勾选就提前说明会收回什么。 -->
          <div v-if="removed" aria-live="polite" data-scope-removed>
            <OsNotice kind="warn">
              {{ removed }}
              {{
                $t(
                  `osAccess.hcm.scope${limit ? 'RemovedLimit' : 'RemovedMember'}`,
                )
              }}
            </OsNotice>
          </div>
          <label v-if="!limit" class="scope-field">
            <span>
              {{ $t('hcm.scope.start') }}
              <small>{{ $t('hcm.scope.optional') }}</small>
            </span>
            <a-input
              type="datetime-local"
              step="1"
              :disabled="pending"
              data-scope="from"
              v-model:value="form.from"
            />
          </label>
          <label class="scope-field">
            <span>
              {{ $t('hcm.scope.end') }}
              <small>{{ $t('osAccess.hcm.required') }}</small>
            </span>
            <a-input
              type="datetime-local"
              step="1"
              :disabled="pending"
              data-scope="until"
              v-model:value="form.until"
            />
          </label>
        </template>
        <label class="scope-field">
          <span>
            {{ $t('hcm.scope.reason') }}
            <small>{{ $t('osAccess.hcm.required') }}</small>
          </span>
          <a-textarea
            v-model:value="form.reason"
            data-scope="reason"
            :disabled="pending"
            :rows="2"
            :maxlength="500"
          />
        </label>
      </template>
      <div class="scope-actions">
        <a-button
          data-scope="cancel"
          :disabled="pending"
          @click="emit('cancel')"
        >
          {{ $t('hcm.scope.cancel') }}
        </a-button>
        <a-button
          v-if="form"
          type="primary"
          :loading="pending"
          data-scope="preview"
          @click="preview"
        >
          {{ $t('hcm.account.preview') }}
        </a-button>
      </div>
    </template>
  </section>
</template>
<style scoped>
.scope-editor,
.scope-field {
  display: grid;
  gap: var(--os-s4);
  min-width: 0;
  font-size: var(--os-t-md);
  line-height: var(--os-lh);
  color: var(--os-ink);
}

.scope-field {
  gap: var(--os-s2);
}

.scope-editor h3,
.scope-field > span {
  margin: 0;
  font-weight: var(--os-w-medium);
}

/* 必填、选填和对象编号都用小一号的说明字。 */
.scope-editor small,
.scope-hint {
  margin: 0;
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-normal);
  color: var(--os-ink-2);
}

.scope-head {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2) var(--os-s3);
  align-items: center;
}

.scope-head > button {
  margin-left: auto;
}

/* 事项按钮：蓝色只表示当前选中。 */
.scope-items {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
}

.scope-items button {
  min-height: var(--os-ctl);
  padding: 0 var(--os-s4);
  overflow-wrap: anywhere;
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);

  &:hover {
    background: var(--os-hover);
  }

  &[aria-pressed='true'] {
    font-weight: var(--os-w-bold);
    color: var(--os-action);
    background: var(--os-selected);
    border-color: var(--os-action);
  }
}

.scope-group {
  display: grid;
  gap: var(--os-s3);
  min-width: 0;
  padding: var(--os-s2) var(--os-s4) var(--os-s4);
  margin: 0;
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-md);
}

.scope-group legend {
  padding: 0 var(--os-s1);
  font-weight: var(--os-w-bold);
}

/* 放得下两列就两列，窄了自动一列。 */
.scope-choices {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 170px), 1fr));
  gap: var(--os-s2);
}

.scope-choice {
  display: flex;
  gap: var(--os-s2);
  align-items: center;
  min-height: var(--os-ctl);
  padding: var(--os-s2) var(--os-s3);
  cursor: pointer;
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);

  &:has(:checked) {
    background: var(--os-selected);
    border-color: var(--os-action);
  }
}

.scope-choice input {
  flex: none;
  width: 18px;
  height: 18px;
  accent-color: var(--os-action);
}

.scope-choice span {
  min-width: 0;
  overflow-wrap: anywhere;
}

.scope-choice small {
  display: block;
}

.scope-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
  padding-top: var(--os-s4);
  border-top: var(--os-bw) solid var(--os-line);
}
</style>
