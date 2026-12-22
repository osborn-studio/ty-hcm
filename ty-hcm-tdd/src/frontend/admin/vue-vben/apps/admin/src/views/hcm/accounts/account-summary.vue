<script lang="ts" setup>
// 账号摘要为独立只读组件，不发起请求，也不渲染凭据或核准依据。
import { computed } from 'vue';

import { $t } from '@vben/locales';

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
  /** 当前账号详情；缺省时按空详情展示。 */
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

/** 普通文本缺省时使用统一占位符。 */
function text(value?: string): string {
  return value || '—';
}

/** 已知状态使用指定翻译键，未知状态只读展示原值。 */
function statusText(value?: string): string {
  // 仅接受需求定义的两种状态翻译。
  if (value === 'NORMAL' || value === 'DISABLED') {
    return $t(`hcm.account.state.${value}`);
  }
  return text(value);
}

/** 动作只使用约定的六种大写翻译键。 */
function actionText(value?: string): string {
  // 未定义动作不拼接翻译键，按普通缺失文本处理。
  const action = ACCOUNT_ACTIONS.find((item) => item === value);
  return action ? $t(`hcm.account.action.${action}`) : text(value);
}

/** 十进制非负整数不做数值转换，避免 int64 字符串损失精度。 */
function validCount(value?: string): boolean {
  return typeof value === 'string' && /^\d+$/.test(value);
}

/** 两项终止计数都必须完整合法。 */
function validCounts(impact?: AccountImpact): boolean {
  return validCount(impact?.assignments) && validCount(impact?.delegations);
}

/** 非法计数不展示原值，以占位符配合无效提示阻止确认。 */
function countText(value?: string): string {
  return validCount(value) ? (value as string) : '—';
}
</script>

<template>
  <section aria-live="polite">
    <!-- 复核页只展示固定白名单字段，额外传入的敏感字段不会进入模板。 -->
    <template v-if="isReview">
      <h2 class="mb-2 text-lg font-semibold">
        {{ $t('hcm.account.review') }}
      </h2>
      <dl class="grid gap-4 rounded-lg border p-4">
        <div class="flex items-start justify-between gap-3">
          <dt>{{ $t('hcm.account.review') }}</dt>
          <dd>{{ actionText(props.impact?.action) }}</dd>
        </div>
        <div class="flex items-start justify-between gap-3">
          <dt>{{ $t('hcm.account.username') }}</dt>
          <dd class="break-all">{{ text(props.impact?.username) }}</dd>
        </div>
        <div class="flex items-start justify-between gap-3">
          <dt>{{ $t('hcm.account.realname') }}</dt>
          <dd class="break-all">{{ text(props.impact?.realname) }}</dd>
        </div>
        <div class="flex items-start justify-between gap-3">
          <dt>{{ $t('hcm.account.status') }}</dt>
          <dd>{{ statusText(props.impact?.status) }}</dd>
        </div>
        <div class="flex items-start justify-between gap-3">
          <dt>{{ $t('hcm.account.previousPerson') }}</dt>
          <dd class="break-all">{{ text(props.impact?.previousPerson) }}</dd>
        </div>
        <div class="flex items-start justify-between gap-3">
          <dt>{{ $t('hcm.account.nextPerson') }}</dt>
          <dd class="break-all">{{ text(props.impact?.nextPerson) }}</dd>
        </div>
        <div class="flex items-start justify-between gap-3">
          <dt>{{ $t('hcm.account.realname') }}</dt>
          <dd class="break-all">{{ text(props.impact?.nextName) }}</dd>
        </div>
        <div class="flex items-start justify-between gap-3">
          <dt>{{ $t('hcm.account.assignments') }}</dt>
          <dd class="break-all font-semibold tabular-nums">
            {{ countText(props.impact?.assignments) }}
          </dd>
        </div>
        <div class="flex items-start justify-between gap-3">
          <dt>{{ $t('hcm.account.delegations') }}</dt>
          <dd class="break-all font-semibold tabular-nums">
            {{ countText(props.impact?.delegations) }}
          </dd>
        </div>
        <div class="flex items-start justify-between gap-3">
          <dt>{{ $t('hcm.account.reason') }}</dt>
          <dd class="whitespace-pre-wrap break-words">
            {{ text(props.reason) }}
          </dd>
        </div>
      </dl>

      <p
        v-if="props.impact?.preservesAdmin"
        class="bg-primary/5 text-primary mt-4 rounded-md p-3"
        data-admin="preserved"
      >
        {{ $t('hcm.admin.preserved') }}
      </p>
      <!-- 会话、启用和开户提示按影响及动作分别显示。 -->
      <p
        v-if="props.impact?.invalidateSessions"
        class="text-muted-foreground mt-4"
      >
        {{ $t('hcm.account.invalidateSessions') }}
      </p>
      <p
        v-if="props.impact?.action === 'ENABLE'"
        class="text-muted-foreground mt-4"
      >
        {{ $t('hcm.account.enableNotice') }}
      </p>
      <p
        v-if="props.impact?.action === 'CREATE'"
        class="text-muted-foreground mt-4"
      >
        {{ $t('hcm.account.createNotice') }}
      </p>
      <p v-if="reviewInvalid" class="text-destructive mt-4" role="alert">
        {{ $t('hcm.account.invalidImpact') }}
      </p>

      <div class="mt-6 flex flex-wrap justify-end gap-2">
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
          {{ $t('hcm.account.confirm') }}
        </a-button>
      </div>
    </template>

    <dl v-else class="grid gap-4 rounded-lg border p-4">
      <div class="flex items-start justify-between gap-3">
        <dt>{{ $t('hcm.account.username') }}</dt>
        <dd class="break-all">{{ text(props.row?.username) }}</dd>
      </div>
      <div class="flex items-start justify-between gap-3">
        <dt>{{ $t('hcm.account.realname') }}</dt>
        <dd class="break-all">{{ text(props.row?.realname) }}</dd>
      </div>
      <div class="flex items-start justify-between gap-3">
        <dt>{{ $t('hcm.account.status') }}</dt>
        <dd>{{ statusText(props.row?.status) }}</dd>
      </div>
      <div class="flex items-start justify-between gap-3">
        <dt>{{ $t('hcm.account.personKey') }}</dt>
        <dd class="break-all">
          {{ props.row?.personKey || $t('hcm.account.unbound') }}
        </dd>
      </div>
      <div class="flex items-start justify-between gap-3">
        <dt>{{ $t('hcm.account.roles') }}</dt>
        <dd>
          <!-- 无角色与角色列表分开呈现，避免空白含义不清。 -->
          <span v-if="!props.row?.roles?.length" class="text-muted-foreground">
            {{ $t('hcm.account.noRoles') }}
          </span>
          <ul v-else class="flex flex-wrap justify-end gap-1">
            <li v-for="role in props.row.roles" :key="role">{{ role }}</li>
          </ul>
        </dd>
      </div>
      <div class="flex items-start justify-between gap-3">
        <dt>{{ $t('hcm.account.currentAssignments') }}</dt>
        <dd class="break-all tabular-nums" data-account="assignments">
          {{ countText(props.row?.assignments) }}
        </dd>
      </div>
      <div class="flex items-start justify-between gap-3">
        <dt>{{ $t('hcm.account.startAt') }}</dt>
        <dd class="break-all">{{ text(props.row?.startAt) }}</dd>
      </div>
      <div class="flex items-start justify-between gap-3">
        <dt>{{ $t('hcm.account.endAt') }}</dt>
        <dd class="break-all">
          {{ props.row?.endAt || $t('hcm.account.unlimited') }}
        </dd>
      </div>
      <div class="flex items-start justify-between gap-3">
        <dt>{{ $t('hcm.account.boundAt') }}</dt>
        <dd class="break-all">{{ text(props.row?.boundAt) }}</dd>
      </div>
    </dl>
  </section>
</template>
