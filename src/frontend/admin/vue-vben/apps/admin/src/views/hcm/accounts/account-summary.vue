<script lang="ts" setup>
// 账号摘要为独立只读组件，不发起请求，也不渲染凭据或核准依据。
import { computed } from 'vue';

import { $t } from '@vben/locales';

import { OsChange, OsFacts, OsNotice, OsStatus } from '#/components/os';

import MomentText from '../allocations/moment-text.vue';
import { countText, validCount } from '../allocations/show';

interface AccountRow {
  /** 当前及预约角色分配数，与预览的终止数量分开显示。 */
  assignments?: string;
  /** 登录名。 */
  username?: string;
  /** 账号姓名。 */
  realname?: string;
  /** 账号状态。 */
  status?: string;
  /** 当前人员稳定键，始终按字符串展示。 */
  personKey?: string;
  /** 当前角色名称列表。 */
  roles?: string[];
  /** 成员关系生效时间，保留 ISO 原文。 */
  startAt?: string;
  /** 成员关系截止时间，保留 ISO 原文。 */
  endAt?: string;
  /** 当前人员关联时间，保留 ISO 原文。 */
  boundAt?: string;
}

interface AccountImpact {
  /** 待复核的大写操作动作。 */
  action?: string;
  /** 登录名。 */
  username?: string;
  /** 账号姓名。 */
  realname?: string;
  /** 操作后的目标状态。 */
  status?: string;
  /** 原人员稳定键。 */
  previousPerson?: string;
  /** 新人员稳定键。 */
  nextPerson?: string;
  /** 新人员姓名。 */
  nextName?: string;
  /** 将终止的分配数，使用十进制字符串。 */
  assignments?: string;
  /** 将终止的委托数，使用十进制字符串。 */
  delegations?: string;
  /** 操作是否使现有会话失效。 */
  invalidateSessions?: boolean;
  /** 核准本人的首次关联保留原管理授权。 */
  preservesAdmin?: boolean;
}

const props = defineProps<{
  /** 操作影响摘要；传入后进入复核模式。 */
  impact?: AccountImpact;
  /** 调用方是否已判定影响摘要无效。 */
  invalid?: boolean;
  /** 是否正在等待确认结果。 */
  pending?: boolean;
  /** 本次操作原因。 */
  reason?: string;
  /** 当前账号详情；复核时用它写出现在的状态。 */
  row?: AccountRow;
}>();

const emit = defineEmits<{
  /** 返回编辑，不携带参数。 */
  back: [];
  /** 取消操作，不携带参数。 */
  cancel: [];
  /** 确认操作，不携带参数。 */
  confirm: [];
}>();

// 仅六种已定义动作可以使用对应翻译键。
const ACCOUNT_ACTIONS = [
  'BIND',
  'CREATE',
  'DISABLE',
  'ENABLE',
  'REBIND',
  'UNBIND',
] as const;

// 是否进入复核模式只由影响摘要决定。
const isReview = computed(() => Boolean(props.impact));

// 外部无效标记与本地计数校验共同决定能否确认。
const reviewInvalid = computed(
  () => Boolean(props.invalid) || !validCounts(props.impact),
);

/** 已知状态使用指定翻译键，未知状态只读展示原值。 */
function statusText(value?: string): string {
  // 仅接受需求定义的两种状态翻译。
  if (value === 'NORMAL' || value === 'DISABLED') {
    return $t(`hcm.account.state.${value}`);
  }
  return value || $t('os.none');
}

/** 正常用对勾，其他状态用说明图形，不当成出错。 */
function statusKind(value?: string) {
  return value === 'NORMAL' ? 'good' : 'note';
}

// 本次动作，未定义的动作不拼接翻译键。
const action = computed(() =>
  ACCOUNT_ACTIONS.find((item) => item === props.impact?.action),
);
const actionText = computed(() =>
  action.value
    ? $t(`hcm.account.action.${action.value}`)
    : props.impact?.action || $t('os.none'),
);

// 确认按钮写动作和对象。
const confirmText = computed(() =>
  action.value
    ? $t(`osAccess.hcm.accountConfirm${action.value}`)
    : $t('hcm.account.confirm'),
);

// 会终止授权的三种动作，确认前先写清后果。
const effect = computed(() =>
  ['DISABLE', 'REBIND', 'UNBIND'].includes(action.value ?? '')
    ? $t(`osAccess.hcm.accountEffect${action.value}`)
    : '',
);

/** 两项终止计数都必须完整合法。 */
function validCounts(impact?: AccountImpact): boolean {
  return validCount(impact?.assignments) && validCount(impact?.delegations);
}

/** 人员写姓名和标识，没有人员写未关联。 */
function personText(key?: string, name?: string): string {
  if (!key) return $t('hcm.account.unbound');
  return name ? `${name} · ${key}` : key;
}

// 只有真的改变的项目才进变化表，没变的留在下面的资料里。
const personChanged = computed(
  () =>
    (props.impact?.previousPerson ?? '') !== (props.impact?.nextPerson ?? ''),
);
const statusChanged = computed(
  () => !!props.row?.status && props.row.status !== props.impact?.status,
);
const changes = computed(() => {
  const { nextName, nextPerson, previousPerson, status } = props.impact ?? {};
  return [
    statusChanged.value && {
      after: statusText(status),
      before: statusText(props.row?.status),
      label: $t('hcm.account.status'),
    },
    personChanged.value && {
      after: personText(nextPerson, nextName),
      before: personText(previousPerson),
      label: $t('hcm.account.personKey'),
    },
  ].filter((item) => !!item);
});

/** 按固定白名单列出复核资料，额外传入的敏感字段不会进入模板。 */
const reviewFacts = computed(() => {
  const { assignments, delegations, nextName, nextPerson, realname, username } =
    props.impact ?? {};
  const facts = [
    { key: 'username', value: username },
    { key: 'realname', value: realname },
    !statusChanged.value && { key: 'status' },
    !personChanged.value && {
      key: 'personKey',
      value: personText(nextPerson, nextName),
    },
    { key: 'assignments', value: countText(assignments) },
    { key: 'delegations', value: countText(delegations) },
    { key: 'reason', value: props.reason },
  ];
  return facts.filter((item) => !!item).map((item) => labelled(item));
});

/** 补上项目名称，词条键与资料键同名。 */
function labelled(item: { key: string; value?: string }) {
  return { ...item, label: $t(`hcm.account.${item.key}`) };
}

// 当前详情的固定顺序，状态、角色和时刻由插槽写。
const detailFacts = computed(() =>
  [
    { key: 'username', value: props.row?.username },
    { key: 'realname', value: props.row?.realname },
    { key: 'status' },
    { key: 'personKey', value: personText(props.row?.personKey) },
    { key: 'roles' },
    { key: 'currentAssignments' },
    { key: 'startAt' },
    { key: 'endAt' },
    { key: 'boundAt' },
  ].map((item) => labelled(item)),
);
</script>

<template>
  <section aria-live="polite" class="account-summary">
    <template v-if="isReview">
      <header>
        <h2>{{ $t('hcm.account.review') }}</h2>
        <p>{{ actionText }}</p>
      </header>

      <!-- 先写后果，再写改前改后，最后是影响数量和原因。 -->
      <OsNotice v-if="effect" kind="warn">{{ effect }}</OsNotice>
      <OsChange
        v-if="changes.length > 0"
        :keep="$t('osAccess.hcm.accountKeep')"
        :rows="changes"
      />
      <OsFacts :rows="reviewFacts">
        <template #status>
          <OsStatus :kind="statusKind(props.impact?.status)">
            {{ statusText(props.impact?.status) }}
          </OsStatus>
        </template>
      </OsFacts>

      <!-- 会话、启用和开户提示按影响及动作分别显示。 -->
      <OsNotice v-if="props.impact?.preservesAdmin" data-admin="preserved">
        {{ $t('hcm.admin.preserved') }}
      </OsNotice>
      <p v-if="props.impact?.invalidateSessions">
        {{ $t('hcm.account.invalidateSessions') }}
      </p>
      <p v-if="action === 'ENABLE'">{{ $t('hcm.account.enableNotice') }}</p>
      <p v-if="action === 'CREATE'">{{ $t('hcm.account.createNotice') }}</p>
      <OsNotice v-if="reviewInvalid" kind="bad">
        {{ $t('hcm.account.invalidImpact') }}
      </OsNotice>

      <div class="account-summary-actions">
        <a-button
          :disabled="props.pending"
          data-action="cancel"
          @click="emit('cancel')"
        >
          {{ $t('hcm.account.cancel') }}
        </a-button>
        <a-button
          :disabled="props.pending"
          data-action="back"
          @click="emit('back')"
        >
          {{ $t('hcm.account.back') }}
        </a-button>
        <a-button
          :disabled="props.pending || reviewInvalid"
          :loading="props.pending"
          data-action="confirm"
          type="primary"
          @click="emit('confirm')"
        >
          {{ confirmText }}
        </a-button>
      </div>
    </template>

    <OsFacts v-else :rows="detailFacts">
      <template #status>
        <OsStatus :kind="statusKind(props.row?.status)">
          {{ statusText(props.row?.status) }}
        </OsStatus>
      </template>
      <!-- 无角色与角色列表分开呈现，避免空白含义不清。 -->
      <template #roles>
        <span v-if="!props.row?.roles?.length">
          {{ $t('hcm.account.noRoles') }}
        </span>
        <ul v-else class="account-summary-roles">
          <li v-for="role in props.row.roles" :key="role">{{ role }}</li>
        </ul>
      </template>
      <template #currentAssignments>
        <span data-account="assignments">
          {{ countText(props.row?.assignments) }}
        </span>
      </template>
      <!-- 时刻写本地时间和时区，没有截止时间就是长期有效。 -->
      <template #startAt><MomentText :value="props.row?.startAt" /></template>
      <template #endAt>
        <MomentText
          :empty="$t('hcm.account.unlimited')"
          :value="props.row?.endAt"
        />
      </template>
      <template #boundAt><MomentText :value="props.row?.boundAt" /></template>
    </OsFacts>
  </section>
</template>

<style scoped>
.account-summary {
  display: grid;
  gap: var(--os-s4);
  font-size: var(--os-t-md);
  line-height: var(--os-lh);
  color: var(--os-ink);
}

.account-summary h2 {
  margin: 0;
  font-size: var(--os-t-lg);
  font-weight: var(--os-w-bold);
}

.account-summary p {
  margin: 0;
  color: var(--os-ink-2);
}

/* 多个角色各占一行，和左边的项目名对齐。 */
.account-summary-roles {
  padding: 0;
  margin: 0;
  list-style: none;
}

.account-summary-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
}
</style>
