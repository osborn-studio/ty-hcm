<script setup lang="ts">
// 只在获准的选账用户编辑抽屉中挂载，独立的账号版本与通用目录版本不能互换。
import type { Row } from '../../../directory/model';

import type {
  UserEdit,
  UserEditImpact,
  UserEditor,
} from '#/api/composables/enterprise-users';
import type { DirectoryChange } from '#/api/generated/hcm/identity/service/v1';

import { computed, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue';

import { $t, useI18n } from '@vben/locales';

import { Alert, Button, Input, Select, Spin } from 'ant-design-vue';

import {
  enterpriseUsers,
  sealEditor,
} from '#/api/composables/enterprise-users';

import {
  focusReason,
  rememberPopup,
  retainPopup,
} from '../../../access/reason';
import { useReview } from '../../../permission/role/review';
import { resolveMemberReview } from '../../../permission/role/scope-label';
import {
  contextIssue,
  formatScopeTime,
} from '../../../permission/role/scope-time';
import {
  editorChange,
  editorIssue,
  hasIntent,
  initialIntent,
  matchesEditor,
  needsPerson,
  validReview,
} from './editor';
import { messages } from './editor-messages';
import IdentityFields from './identity-fields.vue';
import { hasScope } from './member-scope';
import UserDifferences from './user-differences.vue';
import { linkOptions } from './user-fields';
import UserScopes from './user-scopes.vue';

const props = defineProps<{
  canAssign: boolean;
  focusRole?: Row;
  orgs?: Row[];
  origin?: Row;
  positions?: Row[];
  roles: Row[];
  row: Row;
}>();
const emit = defineEmits<{
  cancel: [];
  denied: [];
  saved: [release: boolean];
}>();
const { t } = useI18n({ messages, useScope: 'local' });
const state = shallowRef<UserEditor>();
const intent = ref(initialIntent());
// 原目录草稿不含身份、分配和事由，关闭保护需同时核对该部分。
const dirty = computed(
  () => JSON.stringify(intent.value) !== JSON.stringify(initialIntent()),
);
const loading = ref(true);
const loadingScope = ref(false);
const waiting = computed(() => loading.value || loadingScope.value);
const sensitive = computed(() => hasIntent(intent.value));
const adminOnly = computed(() => props.focusRole?.code === 'platform:admin');
// 角色入口新增必须包含可核验的个人范围，撤权及管理员办理有各自的确认规则。
const requiresScope = computed(
  () =>
    !!props.focusRole &&
    !adminOnly.value &&
    !intent.value.allocations.some(
      (item) => item.action === 'REVOKE' || hasScope(item),
    ),
);
const fresh = computed(() => needsPerson(intent.value.identity));
// 受管分配不可通过普通目录重复授权，包含当前正在编辑的新分配。
const managedRoles = computed(() =>
  [
    ...(state.value?.assignments ?? []).map(({ roleId }) => roleId),
    ...intent.value.allocations.map(({ view }) => view.roleId),
  ].filter(Boolean),
);
const general = computed(() =>
  linkOptions(props.roles).filter(
    ({ value }) =>
      !intent.value.allocations.some(({ view }) => view.roleId === value),
  ),
);
let active = true;
let request: undefined | UserEdit;
const continuity = ref('');
type ScopeImpact = NonNullable<UserEditImpact['allocations']>[number];

// 区分最后一名管理员和未来管理空档，避免把两类处置要求显示为普通版本冲突。
async function guarded<T>(operation: Promise<T>) {
  continuity.value = '';
  try {
    return await operation;
  } catch (error) {
    const reason = (error as { reason?: string })?.reason;
    if (reason === 'ACCOUNT_LAST_ADMIN')
      continuity.value = $t('hcm.account.lastAdmin');
    if (reason === 'ADMIN_GAP') continuity.value = $t('hcm.admin.gapError');
    throw error;
  }
}

// 高风险操作复用已验证的防重复、过期和原键重试逻辑。
const { impact, busy, issue, clear, preview, confirm } = useReview({
  preview: (input: UserEdit) => guarded(enterpriseUsers.PreviewEditor(input)),
  apply: (input: UserEdit) => guarded(enterpriseUsers.ApplyEditor(input)),
  valid: (result) =>
    Boolean(request && validReview(request, result, intent.value.allocations)),
  denied: () => emit('denied'),
  saved: () =>
    emit(
      'saved',
      Boolean(
        (state.value?.administrator?.self && intent.value.identity) ||
          (intent.value.admin === 'HANDOVER' && !intent.value.from),
      ),
    ),
});

// 只细分拒绝提示，预览会话仍保持 blocked，不产生可提交命令。
const issueLabel = computed(() => {
  const scopes = impact.value?.allocations ?? [];
  if (
    issue.value === 'blocked' &&
    scopes.some(
      ({ review }) =>
        review && contextIssue(state.value?.context, review.context),
    )
  )
    return 'timeZone';
  return issue.value;
});

// 首次读取只使用目标编号。失败时不允许旧的身份与管理资料继续操作。
async function read() {
  loading.value = true;
  clear();
  try {
    const result = await enterpriseUsers.ReadEditor({
      userId: props.row.id ?? 0,
    });
    if (!active) return;
    if (matchesEditor(result, props.row)) state.value = result;
    else issue.value = 'stale';
  } catch (error) {
    if (!active) return;
    const code = Number((error as { code?: number })?.code);
    if (code === 401 || code === 403) emit('denied');
    else issue.value = code === 404 || code === 409 ? 'stale' : 'failed';
  } finally {
    if (active) loading.value = false;
  }
}

// 仅引用当前组件的原因输入区。
const reasonLabel = ref<HTMLElement>();

// 确认与重试保持原始密文、目录掩码、身份动作和同一授权版本。
async function prepare(directory?: DirectoryChange) {
  if (
    !state.value ||
    !sensitive.value ||
    requiresScope.value ||
    busy.value ||
    waiting.value ||
    issue.value === 'stale'
  )
    return;
  const problem = editorIssue(state.value, intent.value);
  if (problem) {
    issue.value = problem;
    if (problem === 'reasonError') await focusReason(reasonLabel.value);
    return;
  }
  try {
    request = sealEditor(
      editorChange(state.value, intent.value, props.row, directory),
    );
  } catch {
    issue.value = 'failed';
    return;
  }
  await preview(request);
}
function back() {
  request = undefined;
  clear();
}
function date(value?: string) {
  return value ? formatScopeTime(value, state.value?.context) || '—' : '—';
}

/** 预览影响按稳定角色键寻找冻结请求。 */
function scopeInput(scope: ScopeImpact) {
  const roleId = scope.review?.roleId;
  if (!roleId) return;
  return request?.allocations?.find((item) => item.roleId === roleId);
}

/** 结构化行与原读取同版核对。 */
function resolvedReview(scope: ScopeImpact) {
  const input = scopeInput(scope);
  const draft = intent.value.allocations.find(
    (item) => item.view.roleId === input?.roleId,
  );
  if (!input || !draft || !scope.review || issue.value === 'blocked') return;
  const fresh =
    needsPerson(request?.identityAction ?? '') && !draft.view.userId;
  return resolveMemberReview(
    fresh ? { ...input, userId: 0 } : input,
    scope.review,
    draft.view,
  );
}

/** 两侧结构化行统一供模板展示。 */
function reviewSides(scope: ScopeImpact) {
  const resolved = resolvedReview(scope);
  return resolved
    ? [
        { name: 'before', rows: resolved.before },
        { name: 'after', rows: resolved.after },
      ]
    : [];
}

/** 成员预览时刻只使用自己的 review 账套上下文。 */
function scopeTime(value: string | undefined, scope: ScopeImpact) {
  const context = scope.review?.context;
  return value ? formatScopeTime(value, context) || '—' : '—';
}

onMounted(read);
onBeforeUnmount(() => {
  active = false;
  back();
});
defineExpose({
  dirty,
  busy,
  impact,
  loading: waiting,
  prepare,
  sensitive,
  fresh,
  managedRoles,
  requiresScope,
});
</script>
<template>
  <section
    data-testid="user-business"
    @keydown.esc.capture="rememberPopup"
    @keydown.esc="retainPopup"
  >
    <Spin v-if="loading" />
    <div v-else-if="state && !impact" :inert="busy">
      <IdentityFields
        v-if="!focusRole || adminOnly"
        v-model="intent"
        :view="state"
        :admin-only="adminOnly"
        @denied="emit('denied')"
      />
      <!-- 首次关联和换绑必须独立选择新身份的通用角色，严禁自动继承。 -->
      <section v-if="fresh && canAssign && !focusRole" class="mb-4 space-y-2">
        <h4 class="font-semibold">{{ t('general') }}</h4>
        <p class="text-muted-foreground text-sm">{{ t('freshRoles') }}</p>
        <Select
          v-model:value="intent.freshRoles"
          mode="multiple"
          class="w-full"
          data-testid="fresh-roles"
          option-filter-prop="label"
          show-search
          :options="general"
        />
      </section>
      <UserScopes
        v-if="canAssign && !adminOnly"
        v-model="intent"
        :roles="focusRole ? [focusRole] : roles"
        :view="state"
        :focus-role="focusRole"
        :origin="origin"
        :linked="!!focusRole?.id && !!row.roleIds?.includes(focusRole.id)"
        @pending="loadingScope = $event"
        @denied="emit('denied')"
      />
      <label v-if="sensitive" ref="reasonLabel" class="mb-4 block">
        <span>{{ $t('hcm.account.reason') }} *</span>
        <Input.TextArea
          v-model:value="intent.reason"
          class="scroll-mb-24"
          data-testid="user-reason"
          :rows="2"
        />
      </label>
    </div>
    <!-- 同一次预览放在原页核对，禁止透传单项票据及展示加密字段。 -->
    <section v-else-if="impact" class="space-y-4" data-testid="user-impact">
      <Alert type="info" show-icon :message="t('preview')" />
      <p>
        {{ request?.directory?.data?.realname || row.realname }} ·
        {{ request?.directory?.data?.username || row.username }}
      </p>
      <UserDifferences
        v-if="request?.directory?.data"
        :before="row"
        :after="request.directory.data"
        :orgs="orgs"
        :positions="positions"
        :roles="roles"
      />
      <div v-if="impact.identity" class="space-y-2 rounded-lg border p-4">
        <h4 class="font-semibold">
          {{ $t(`hcm.account.action.${impact.identity.action}`) }}
        </h4>
        <p>
          {{ $t('hcm.account.previousPerson') }} ·
          {{ impact.identity.previousPerson || '—' }}
        </p>
        <p>
          {{ $t('hcm.account.nextPerson') }} · {{ impact.identity.nextName }}
          {{ impact.identity.nextPerson || '—' }}
        </p>
        <p>
          {{ $t('hcm.account.assignments') }} ·
          {{ impact.identity.assignments }}
        </p>
        <p>
          {{ $t('hcm.account.delegations') }} ·
          {{ impact.identity.delegations }}
        </p>
        <p v-if="impact.identity.preservesAdmin">
          {{ $t('hcm.admin.preserved') }}
        </p>
        <p v-if="impact.identity.invalidateSessions">
          {{ $t('hcm.account.invalidateSessions') }}
        </p>
      </div>
      <div v-if="impact.administrator" class="space-y-2 rounded-lg border p-4">
        <h4 class="font-semibold">
          {{ $t(`hcm.admin.${impact.administrator.action}`) }} ·
          {{ impact.administrator.bookName }}
        </h4>
        <p>
          {{ impact.administrator.personName }} ·
          {{ impact.administrator.personKey || impact.administrator.username }}
        </p>
        <p>
          {{ date(impact.administrator.from) }} –
          {{ date(impact.administrator.until) }}
        </p>
        <p>
          {{ $t('hcm.admin.gapBefore') }} ·
          {{ date(impact.administrator.gapBefore) }}
        </p>
        <p>
          {{ $t('hcm.admin.gapAfter') }} ·
          {{ date(impact.administrator.gapAfter) }}
        </p>
      </div>
      <div
        v-for="(scope, n) in impact.allocations"
        :key="scope.review?.roleId ?? n"
        class="space-y-2 rounded-lg border p-4"
      >
        <h4 v-if="scope.review && issue !== 'blocked'" class="font-semibold">
          {{ scope.roleName }} · {{ $t(`hcm.scope.${scope.review.action}`) }}
        </h4>
        <template v-if="resolvedReview(scope)">
          <p v-if="scope.review?.action === 'ASSIGN'">
            {{ $t('hcm.scope.requestUntil') }} ·
            {{ scopeTime(scope.until, scope) }}
          </p>
          <section
            v-for="side in reviewSides(scope)"
            :key="side.name"
            class="space-y-2"
          >
            <h5>{{ $t(`hcm.scope.${side.name}`) }}</h5>
            <p v-if="side.rows.length === 0">{{ $t('hcm.scope.none') }}</p>
            <article
              v-for="line in side.rows"
              v-else
              :key="`${line.itemId}:${line.objectId}`"
              class="rounded border p-2"
            >
              <p>
                {{ line.itemName }} · {{ line.objectName }} ·
                {{ line.group || '—' }}
              </p>
              <p>
                {{
                  line.immediate
                    ? $t('hcm.scope.afterConfirm')
                    : scopeTime(line.from, scope)
                }}
                – {{ scopeTime(line.until, scope) }}
              </p>
              <p>
                {{ $t('hcm.scope.dates') }} · {{ line.dateFrom }} –
                {{ line.dateTo }}
              </p>
            </article>
          </section>
        </template>
        <p v-else>{{ $t('hcm.scope.unresolved') }}</p>
        <p>
          {{ $t('hcm.scope.members') }} {{ scope.members }} ·
          {{ $t('hcm.scope.rules') }} {{ scope.rules }} ·
          {{ $t('hcm.scope.tasks') }} {{ scope.tasks }}
        </p>
      </div>
      <p class="break-words">
        {{ $t('hcm.account.reason') }} · {{ intent.reason }}
      </p>
    </section>
    <Alert
      v-if="issue"
      class="my-3"
      show-icon
      type="warning"
      :message="continuity || t(issueLabel)"
      data-testid="user-issue"
    />
    <Button v-if="!state && !loading && issue !== 'stale'" @click="read">
      {{ $t('hcm.account.refresh') }}
    </Button>
    <footer
      v-if="impact"
      class="bg-card sticky bottom-0 z-10 mt-4 flex justify-end gap-2 border-t py-3"
    >
      <Button data-testid="cancel" :disabled="busy" @click="emit('cancel')">
        {{ $t('hcm.account.cancel') }}
      </Button>
      <Button
        data-testid="user-back"
        :disabled="busy || issue === 'retry'"
        @click="back"
      >
        {{ $t('hcm.account.back') }}
      </Button>
      <Button
        type="primary"
        data-testid="user-confirm"
        :disabled="issue === 'blocked'"
        :loading="busy"
        @click="confirm()"
      >
        {{ issue === 'retry' ? t('retryButton') : $t('hcm.account.confirm') }}
      </Button>
    </footer>
  </section>
</template>
