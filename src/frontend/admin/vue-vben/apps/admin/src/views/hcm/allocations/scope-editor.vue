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

import {
  editScope,
  eligible,
  makeRequest,
  objects,
  reviewScope,
  selectable,
} from './scope-form';
import ScopeReview from './scope-review.vue';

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
  view.value = undefined;
  form.value = undefined;
  revoking.value = false;
}
/** 失权及单条不可见均关闭相应资料，保留其他平台入口。 */
function reject(error: unknown, confirm = false) {
  if (!active) return;
  const code = Number((error as { code?: number })?.code);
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
  <section class="space-y-4">
    <p
      v-if="failure"
      role="alert"
      class="bg-destructive/5 text-destructive rounded-md p-3"
    >
      <span v-if="accepted">{{ $t('hcm.scope.accepted') }} </span>
      {{ $t(`hcm.scope.${failure}`) }}
      <a-button
        v-if="!view || invalid"
        type="link"
        :disabled="pending"
        @click="refresh"
      >
        {{ $t('hcm.personal.refresh') }}
      </a-button>
    </p>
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
      <div v-if="subject" class="space-y-2">
        <h3 class="font-semibold">{{ subject }}</h3>
        <a-select
          v-if="!accepted && failure !== 'denied'"
          data-scope="role"
          class="w-full"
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
      <template v-if="view && form">
        <div class="bg-muted/60 rounded-lg border p-3">
          <div class="flex items-center justify-between gap-3">
            <strong>{{ view.roleName }}</strong>
            <a-tag v-if="!limit" :color="view.assigned ? 'green' : 'default'">
              {{
                $t(
                  view.assigned ? 'hcm.scope.assigned' : 'hcm.scope.unassigned',
                )
              }}
            </a-tag>
          </div>
          <p class="text-muted-foreground mt-1 text-sm">
            {{ $t(limit ? 'hcm.scope.limitHelp' : 'hcm.scope.memberHelp') }}
          </p>
          <a-button
            v-if="view.assigned && !limit"
            type="link"
            class="mt-1"
            :danger="!revoking"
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
        <p v-if="revoking" class="text-destructive">
          {{ $t('hcm.scope.revokeHelp') }}
        </p>
        <template v-else>
          <div v-if="limit" class="flex flex-wrap gap-2">
            <a-button
              v-for="(item, n) in view.items"
              :key="item.id"
              :type="form.index === n ? 'primary' : 'default'"
              :disabled="pending"
              :data-item="item.id"
              @click="choose(n)"
            >
              {{ item.name }}
            </a-button>
          </div>
          <div
            v-for="g in groups"
            :key="g.item.id"
            class="space-y-3 rounded-lg border p-4"
          >
            <div class="flex items-center justify-between gap-2">
              <strong>{{ g.item.name }}</strong>
              <div class="text-muted-foreground text-xs tabular-nums">
                {{ g.selection.ids.length }} / {{ g.options.length }}
              </div>
            </div>
            <p
              v-if="g.options.length === 0"
              class="text-muted-foreground text-sm"
            >
              {{ $t('hcm.scope.noLimit') }}
            </p>
            <div v-else class="grid gap-2 sm:grid-cols-2">
              <label
                v-for="o in g.options"
                :key="o.id"
                class="flex cursor-pointer items-center gap-2 rounded-md border p-2"
                :class="
                  g.selection.ids.includes(o.id ?? '')
                    ? 'bg-primary/5 border-primary'
                    : ''
                "
              >
                <input
                  v-model="g.selection.ids"
                  class="accent-primary size-4"
                  type="checkbox"
                  :data-choice="`${g.item.id}-${o.id}`"
                  :value="o.id"
                  :disabled="pending"
                />
                <span class="min-w-0 break-all">
                  {{ o.name }}
                  <small class="text-muted-foreground block text-xs">
                    {{ o.kind }} · {{ o.key }}
                    {{ o.group ? ` / ${o.group}` : '' }}
                  </small>
                </span>
              </label>
            </div>
            <p
              v-if="!limit && g.item.until"
              class="text-muted-foreground text-xs"
            >
              {{ $t('hcm.scope.ceilingUntil') }}
              {{ new Date(g.item.until).toLocaleString() }}
            </p>
            <div v-if="!limit && g.selection.ids.length > 0" class="space-y-2">
              <span class="text-sm">{{ $t('hcm.scope.dates') }}</span>
              <div class="grid grid-cols-2 gap-2">
                <a-input
                  type="date"
                  :aria-label="$t('hcm.scope.dateFrom')"
                  :disabled="pending"
                  v-model:value="g.selection.dateFrom"
                />
                <a-input
                  type="date"
                  :aria-label="$t('hcm.scope.dateTo')"
                  :disabled="pending"
                  v-model:value="g.selection.dateTo"
                />
              </div>
            </div>
          </div>
          <p v-if="groups.length === 0" class="text-muted-foreground">
            {{ $t('hcm.scope.noLimit') }}
          </p>
          <div class="space-y-3">
            <div v-if="!limit" class="block space-y-1">
              <p class="font-medium">
                {{ $t('hcm.scope.start') }} ·
                {{ $t('hcm.scope.optional') }}
              </p>
              <a-input
                type="datetime-local"
                step="1"
                :disabled="pending"
                data-scope="from"
                v-model:value="form.from"
              />
            </div>
            <div class="block space-y-1">
              <p class="font-medium">{{ $t('hcm.scope.end') }} *</p>
              <a-input
                type="datetime-local"
                step="1"
                :disabled="pending"
                data-scope="until"
                v-model:value="form.until"
              />
            </div>
          </div>
        </template>
        <div class="block space-y-1">
          <p class="font-medium">{{ $t('hcm.scope.reason') }} *</p>
          <a-textarea
            v-model:value="form.reason"
            data-scope="reason"
            :disabled="pending"
            :rows="2"
            :maxlength="500"
          />
        </div>
      </template>
      <div class="flex justify-end gap-3 border-t pt-4">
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
          :danger="revoking"
          @click="preview"
        >
          {{ $t('hcm.account.preview') }}
        </a-button>
      </div>
    </template>
  </section>
</template>
