<script setup lang="ts">
// 只在获准的选账用户编辑抽屉中挂载，独立的账号版本与通用目录版本不能互换。
import type { Row } from '../../../directory/model';

import type {
  UserEdit,
  UserEditImpact,
  UserEditor,
} from '#/api/composables/enterprise-users';
import type { DirectoryChange } from '#/api/generated/hcm/identity/service/v1';

import {
  computed,
  onBeforeUnmount,
  onMounted,
  ref,
  shallowRef,
  watch,
} from 'vue';

import { $t, useI18n } from '@vben/locales';

import { Button, Input, Select, Spin } from 'ant-design-vue';

import {
  enterpriseUsers,
  sealEditor,
} from '#/api/composables/enterprise-users';
import { OsChange, OsFacts, OsNotice } from '#/components/os';

import {
  focusReason,
  rememberPopup,
  retainPopup,
} from '../../../access/reason';
import { draftChanged } from '../../../directory/drawer-layer';
import { useWords } from '../../../directory/words';
import { useReview } from '../../../permission/role/review';
import { resolveMemberReview } from '../../../permission/role/scope-label';
import {
  contextIssue,
  formatScopeTime,
} from '../../../permission/role/scope-time';
import { showAlert } from '../../../person-link/form';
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
import { draftEdited } from './user-scope';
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
  link: [reason: string];
  saved: [release: boolean];
}>();
const { t } = useI18n({ messages, useScope: 'local' });
const w = useWords();
const state = shallowRef<UserEditor>();
const intent = ref(initialIntent());
// 原目录草稿不含身份、分配和事由，关闭保护需同时核对该部分。
// 只是打开、没有改过的范围草稿不算更改。
const dirty = computed(() =>
  draftChanged(initialIntent(), {
    ...intent.value,
    allocations: intent.value.allocations.filter((item) => draftEdited(item)),
  }),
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
// 上一份申请只存为待核，还没有生效。开始下一次预览时撤下提示。
const held = ref(false);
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

// 可以改完再办的拒绝，各自给出提示。
const explained: Record<string, string> = {
  ACCOUNT_LINK_REVIEW: 'linkReview',
  GRANT_UNAPPROVED: 'unapproved',
};
// 高风险操作复用已验证的防重复、过期和原键重试逻辑。
const { impact, busy, issue, clear, preview, confirm } = useReview({
  preview: (input: UserEdit) => guarded(enterpriseUsers.PreviewEditor(input)),
  apply: (input: UserEdit) => guarded(enterpriseUsers.ApplyEditor(input)),
  valid: (result) =>
    Boolean(request && validReview(request, result, intent.value.allocations)),
  denied: () => emit('denied'),
  explain: (reason) => explained[reason],
  held: () => {
    request = undefined;
    intent.value = initialIntent();
    held.value = true;
  },
  saved: () =>
    emit(
      'saved',
      Boolean(
        (state.value?.administrator?.self && intent.value.identity) ||
          (intent.value.admin === 'HANDOVER' && !intent.value.from),
      ),
    ),
});
// 改去提交「对应员工」，填过的原因带过去，这里不再算有没保存的内容。
function carry() {
  const { reason } = intent.value;
  clear();
  intent.value = initialIntent();
  emit('link', reason);
}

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
// 说明在表单最下面，长表单里看不见。没写原因时已经移到原因框，不再滚走。
const panel = ref<HTMLElement>();
watch(issue, (now) => {
  if (now && now !== 'reasonError') void showAlert(panel.value);
});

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
  held.value = false;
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
  if (!value) return w('none');
  return formatScopeTime(value, state.value?.context) || w('unread');
}

// 停用或重新启用。
const switching = computed(() =>
  ['DISABLE', 'ENABLE'].includes(impact.value?.identity?.action ?? ''),
);
// 启停只改账号状态，其余动作改关联的人。人员标识和姓名都由服务端给出。
const person = computed(() => {
  const made = impact.value?.identity;
  if (!made) return [];
  if (switching.value) {
    const [before, after] =
      made.action === 'DISABLE' ? ['on', 'off'] : ['off', 'on'];
    return [
      {
        label: $t('hcm.account.status'),
        before: w(`value.${before}`),
        after: w(`value.${after}`),
      },
    ];
  }
  const next = [made.nextName, made.nextPerson].filter(Boolean).join(' ');
  const unbound = $t('hcm.account.unbound');
  return [
    {
      label: w('user.person'),
      before: made.previousPerson || unbound,
      after: next || unbound,
    },
  ];
});
// 启停时关联的人不变，写在变化表最后一行。
const samePerson = computed(() =>
  switching.value
    ? w('user.samePerson', {
        person:
          impact.value?.identity?.previousPerson || $t('hcm.account.unbound'),
      })
    : undefined,
);
// 会终止几份分配和几份委托，数字由服务端核定。
const ended = computed(() => [
  {
    key: 'assignments',
    label: $t('hcm.account.assignments'),
    value: impact.value?.identity?.assignments,
  },
  {
    key: 'delegations',
    label: $t('hcm.account.delegations'),
    value: impact.value?.identity?.delegations,
  },
]);
// 管理权限的起止和两个空档都要能核对。
const administration = computed(() => {
  const made = impact.value?.administrator;
  return [
    {
      key: 'person',
      label: w('user.person'),
      value: [made?.personName, made?.personKey || made?.username]
        .filter(Boolean)
        .join(' · '),
    },
    {
      key: 'period',
      label: w('user.period'),
      value: `${date(made?.from)} – ${date(made?.until)}`,
    },
    {
      key: 'before',
      label: $t('hcm.admin.gapBefore'),
      value: date(made?.gapBefore),
    },
    {
      key: 'after',
      label: $t('hcm.admin.gapAfter'),
      value: date(made?.gapAfter),
    },
  ];
});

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
  if (!value) return w('none');
  return formatScopeTime(value, context) || w('unread');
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
  unknown: computed(() => issue.value === 'retry'),
});
</script>
<template>
  <section
    ref="panel"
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
        @link="emit('link', '')"
      />
      <!-- 首次关联和换绑必须独立选择新身份的通用角色，严禁自动继承。 -->
      <section v-if="fresh && canAssign && !focusRole" class="business-block">
        <h4>{{ t('general') }}</h4>
        <p class="business-note">{{ t('freshRoles') }}</p>
        <Select
          v-model:value="intent.freshRoles"
          mode="multiple"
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
      <label v-if="sensitive" ref="reasonLabel" class="business-reason">
        <span>{{ $t('hcm.account.reason') }} *</span>
        <Input.TextArea
          v-model:value="intent.reason"
          data-testid="user-reason"
          :rows="2"
        />
      </label>
    </div>
    <!-- 同一次预览放在原页核对，禁止透传单项票据及展示加密字段。 -->
    <section
      v-else-if="impact"
      class="business-impact"
      data-testid="user-impact"
    >
      <OsNotice>{{ t('preview') }}</OsNotice>
      <p class="business-who">
        {{ request?.directory?.data?.realname || row.realname }} ·
        {{ request?.directory?.data?.username || row.username }}
      </p>
      <!-- 同一次提交的账号资料改了哪几项。 -->
      <UserDifferences
        v-if="request?.directory?.data"
        :before="row"
        :after="request.directory.data"
        :orgs="orgs"
        :positions="positions"
        :roles="roles"
      />
      <section v-if="impact.identity">
        <h4>{{ $t(`hcm.account.action.${impact.identity.action}`) }}</h4>
        <!-- 先说清原来的登录会断开，再列换成谁。 -->
        <OsNotice v-if="impact.identity.invalidateSessions" kind="warn">
          {{ $t('hcm.account.invalidateSessions') }}
        </OsNotice>
        <OsChange :keep="samePerson" :rows="person" />
        <OsFacts :rows="ended" />
        <p v-if="impact.identity.preservesAdmin">
          {{ $t('hcm.admin.preserved') }}
        </p>
      </section>
      <!-- 管理权限的变更单独一块，空档写在最后。 -->
      <section v-if="impact.administrator">
        <h4>
          {{ $t(`hcm.admin.${impact.administrator.action}`) }} ·
          {{ impact.administrator.bookName }}
        </h4>
        <OsFacts :rows="administration" />
      </section>
      <section
        v-for="(scope, n) in impact.allocations"
        :key="scope.review?.roleId ?? n"
      >
        <h4 v-if="scope.review && issue !== 'blocked'">
          {{ scope.roleName }} · {{ $t(`hcm.scope.${scope.review.action}`) }}
        </h4>
        <template v-if="resolvedReview(scope)">
          <p v-if="scope.review?.action === 'ASSIGN'">
            {{ $t('hcm.scope.requestUntil') }} ·
            {{ scopeTime(scope.until, scope) }}
          </p>
          <div
            v-for="side in reviewSides(scope)"
            :key="side.name"
            class="business-side"
          >
            <h5>{{ $t(`hcm.scope.${side.name}`) }}</h5>
            <p v-if="side.rows.length === 0">{{ $t('hcm.scope.none') }}</p>
            <article
              v-for="line in side.rows"
              v-else
              :key="`${line.itemId}:${line.objectId}`"
            >
              <p>
                {{ line.itemName }} · {{ line.objectName }} ·
                {{ line.group || w('user.noGroup') }}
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
          </div>
        </template>
        <p v-else>{{ $t('hcm.scope.unresolved') }}</p>
        <p>
          {{ $t('hcm.scope.members') }} {{ scope.members }} ·
          {{ $t('hcm.scope.rules') }} {{ scope.rules }} ·
          {{ $t('hcm.scope.tasks') }} {{ scope.tasks }}
        </p>
      </section>
      <p>{{ $t('hcm.account.reason') }} · {{ intent.reason }}</p>
    </section>
    <!-- 待核不是失败也不是已授权，单独说明。 -->
    <OsNotice
      v-if="held"
      class="business-issue"
      data-testid="user-held"
      kind="warn"
      role="status"
    >
      {{ t('held') }}
    </OsNotice>
    <OsNotice
      v-if="issue"
      class="business-issue"
      data-testid="user-issue"
      kind="bad"
      role="alert"
    >
      {{ continuity || t(issueLabel) }}
      <template v-if="issue === 'linkReview'" #action>
        <Button data-testid="link-continue" @click="carry">
          {{ t('linkContinue') }}
        </Button>
      </template>
    </OsNotice>
    <Button v-if="!state && !loading && issue !== 'stale'" @click="read">
      {{ $t('hcm.account.refresh') }}
    </Button>
    <footer v-if="impact">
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
<style scoped>
.business-block,
.business-impact,
.business-impact > section,
.business-side {
  display: grid;
  gap: var(--os-s3);
}

/* 每一类影响单独成块，用横线分开。 */
.business-impact > section {
  padding-top: var(--os-s4);
  border-top: var(--os-bw) solid var(--os-line);
}

.business-impact,
.business-block {
  margin-bottom: var(--os-s4);
  overflow-wrap: anywhere;
}

/* 各块的标题字号不变，只加重。 */
.business-block h4,
.business-impact h4,
.business-side h5 {
  margin: 0;
  font-weight: var(--os-w-bold);
}

.business-who {
  font-weight: var(--os-w-medium);
}

.business-note {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

/* 每个对象一格，起止时间写在下面。 */
.business-side > article {
  padding: var(--os-s3);
  font-size: var(--os-t-sm);
  background: var(--os-sunken);
  border-radius: var(--os-r-md);
}

/* 原因框滚到看得见的位置，不被底部按钮挡住。 */
.business-reason {
  display: grid;
  gap: var(--os-s1);
  margin-bottom: var(--os-s4);

  & > :deep(.ant-input) {
    scroll-margin-bottom: 96px;
  }
}

.business-issue {
  margin: var(--os-s3) 0;
}

/* 确认按钮留在侧栏底部。 */
section > footer {
  position: sticky;
  bottom: 0;
  z-index: 10;
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
  padding: var(--os-s3) 0;
  background: var(--os-surface);
  border-top: var(--os-bw) solid var(--os-line);
}
</style>
