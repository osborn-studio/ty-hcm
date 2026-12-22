<script lang="ts" setup>
// 本组件只复核调用方提供的冻结差异，不读取或提交任何后端数据。
import type { HcmAllocationImpact, HcmAllocationInput } from '#/api';

import { computed } from 'vue';

import { $t } from '@vben/locales';

const props = defineProps<{
  /** 服务端冻结的变更影响。 */
  impact: HcmAllocationImpact;
  /** 与冻结影响对应的原始业务输入。 */
  input: HcmAllocationInput;
  /** 调用方是否已判定预览失效。 */
  invalid: boolean;
  /** 是否正在等待确认结果。 */
  pending: boolean;
  /** 成员显示名称，空值时隐藏成员行。 */
  subject: string;
}>();

const emit = defineEmits<{
  /** 返回修改，不携带参数。 */
  back: [];
  /** 取消办理，不携带参数。 */
  cancel: [];
  /** 确认保存，不携带参数。 */
  confirm: [];
}>();

// 动作仅使用主控约定的三个翻译键。
const ACTIONS = ['LIMIT', 'ASSIGN', 'REVOKE'] as const;
type ScopeAction = (typeof ACTIONS)[number];

// 非空成员名称才占一行，避免空白名称留下无效栏目。
const hasSubject = computed(() => props.subject.trim().length > 0);

// 只为显式填写业务日期的事项生成只读日期行。
const dateChoices = computed(() =>
  (props.input.choices ?? []).filter((choice) =>
    Boolean(choice.dateFrom || choice.dateTo),
  ),
);

// 外部失效、等待、影响不完整或确认标识不完整均禁止确认。
const ready = computed(
  () =>
    !props.invalid &&
    !props.pending &&
    validImpact(props.impact) &&
    validIdentity(props.input) &&
    Boolean(props.impact.ticket?.trim() && props.input.requestKey?.trim()),
);

/** 判断动作是否属于已登记的三个范围操作。 */
function isAction(value?: string): value is ScopeAction {
  return ACTIONS.includes(value as ScopeAction);
}

/** 十进制非负整数保持字符串形态，避免大整数精度损失。 */
function validCount(value?: string): boolean {
  return typeof value === 'string' && /^\d+$/.test(value);
}

/** 前后列表及三项影响计数必须完整。 */
function validImpact(impact: HcmAllocationImpact): boolean {
  return (
    Array.isArray(impact.before) &&
    Array.isArray(impact.after) &&
    validCount(impact.members) &&
    validCount(impact.rules) &&
    validCount(impact.tasks)
  );
}

/** 角色上限对应成员零值，成员分配和撤销必须对应正整数账号。 */
function validIdentity(input: HcmAllocationInput): boolean {
  // 动作和角色编号先通过基础校验。
  if (!isAction(input.action) || !positiveInteger(input.roleId)) return false;
  // 角色上限与成员操作使用不同的成员编号约束。
  return input.action === 'LIMIT'
    ? input.userId === 0
    : positiveInteger(input.userId);
}

/** 正整数编号不接受零、负数、小数或非数值。 */
function positiveInteger(value?: number): boolean {
  return typeof value === 'number' && Number.isInteger(value) && value > 0;
}

/** 已知动作使用约定翻译，未知动作只显示占位符。 */
function actionText(value?: string): string {
  return isAction(value) ? $t(`hcm.scope.${value}`) : '—';
}

/** 非法或缺失计数不展示原值，以免误导复核。 */
function countText(value?: string): string {
  return validCount(value) ? (value as string) : '—';
}

/** 处理确认时再次检查门禁，禁止绕过按钮状态发送事件。 */
function handleConfirm(): void {
  // 只有完整且未在等待中的冻结预览可以回传确认。
  if (ready.value) emit('confirm');
}
</script>

<template>
  <section aria-live="polite" class="grid gap-5">
    <header>
      <h2 class="mb-2 text-lg font-semibold">{{ $t('hcm.scope.review') }}</h2>
      <p class="text-muted-foreground">
        {{ actionText(props.input.action) }} ·
        {{ props.impact.roleName || '—' }}
      </p>
    </header>

    <!-- 身份、影响数量、原因和授权时刻均只读展示。 -->
    <dl class="grid gap-3 rounded-lg border p-4">
      <div class="flex items-start justify-between gap-3">
        <dt>{{ $t('hcm.scope.role') }}</dt>
        <dd class="break-words text-right">
          {{ props.impact.roleName || '—' }}
        </dd>
      </div>
      <div v-if="hasSubject" class="flex items-start justify-between gap-3">
        <dt>{{ $t('hcm.scope.member') }}</dt>
        <dd class="break-words text-right">{{ props.subject }}</dd>
      </div>
      <div class="flex items-start justify-between gap-3">
        <dt v-if="hasSubject">{{ $t('hcm.scope.members') }}</dt>
        <dt
          v-else
          class="scope-members-label"
          :data-label="$t('hcm.scope.members')"
        ></dt>
        <dd class="break-all font-semibold tabular-nums">
          {{ countText(props.impact.members) }}
        </dd>
      </div>
      <div class="flex items-start justify-between gap-3">
        <dt>{{ $t('hcm.scope.rules') }}</dt>
        <dd class="break-all tabular-nums">
          {{ countText(props.impact.rules) }}
        </dd>
      </div>
      <div class="flex items-start justify-between gap-3">
        <dt>{{ $t('hcm.scope.tasks') }}</dt>
        <dd class="break-all tabular-nums">
          {{ countText(props.impact.tasks) }}
        </dd>
      </div>
      <div class="flex items-start justify-between gap-3">
        <dt>{{ $t('hcm.scope.reason') }}</dt>
        <dd class="whitespace-pre-wrap break-words text-right">
          {{ props.input.reason || '—' }}
        </dd>
      </div>
      <div class="flex items-start justify-between gap-3">
        <dt>{{ $t('hcm.scope.start') }}</dt>
        <dd class="break-all text-right">
          {{ props.impact.from || $t('hcm.scope.now') }}
        </dd>
      </div>
      <div class="flex items-start justify-between gap-3">
        <dt>{{ $t('hcm.scope.end') }}</dt>
        <dd class="break-all text-right">{{ props.impact.until || '—' }}</dd>
      </div>
    </dl>

    <!-- 前后完整条件并列复核，空集合明确解释为空数据范围。 -->
    <div class="grid gap-4 md:grid-cols-2">
      <section class="rounded-lg border p-4">
        <h3 class="mb-3 font-medium">{{ $t('hcm.scope.before') }}</h3>
        <p
          v-if="!props.impact.before?.length"
          class="text-muted-foreground"
          data-scope-empty
        >
          {{ $t('hcm.scope.none') }}
        </p>
        <ul v-else class="grid list-disc gap-2 pl-5">
          <li
            v-for="(scope, index) in props.impact.before"
            :key="`before-${index}`"
            class="break-words"
          >
            {{ scope }}
          </li>
        </ul>
      </section>
      <section class="rounded-lg border p-4">
        <h3 class="mb-3 font-medium">{{ $t('hcm.scope.after') }}</h3>
        <p
          v-if="!props.impact.after?.length"
          class="text-muted-foreground"
          data-scope-empty
        >
          {{ $t('hcm.scope.none') }}
        </p>
        <ul v-else class="grid list-disc gap-2 pl-5">
          <li
            v-for="(scope, index) in props.impact.after"
            :key="`after-${index}`"
            class="break-words"
          >
            {{ scope }}
          </li>
        </ul>
      </section>
    </div>

    <!-- 每个显式日期组独立成行，不展示事项或对象的内部标识。 -->
    <section v-if="dateChoices.length > 0" class="rounded-lg border p-4">
      <h3 class="mb-3 font-medium">{{ $t('hcm.scope.dates') }}</h3>
      <dl class="grid gap-3">
        <div
          v-for="(choice, index) in dateChoices"
          :key="index"
          class="grid gap-2 sm:grid-cols-2"
          data-scope-date
        >
          <div class="flex items-start justify-between gap-3">
            <dt>{{ $t('hcm.scope.start') }}</dt>
            <dd class="break-all text-right">{{ choice.dateFrom || '—' }}</dd>
          </div>
          <div class="flex items-start justify-between gap-3">
            <dt>{{ $t('hcm.scope.end') }}</dt>
            <dd class="break-all text-right">{{ choice.dateTo || '—' }}</dd>
          </div>
        </div>
      </dl>
    </section>

    <div class="flex flex-wrap justify-end gap-2">
      <a-button
        :disabled="props.pending"
        data-scope="cancel"
        @click="emit('cancel')"
      >
        {{ $t('hcm.scope.cancel') }}
      </a-button>
      <a-button
        :disabled="props.pending"
        data-scope="back"
        @click="emit('back')"
      >
        {{ $t('hcm.scope.back') }}
      </a-button>
      <a-button
        :disabled="!ready"
        :loading="props.pending"
        data-scope="confirm"
        type="primary"
        @click="handleConfirm"
      >
        {{ $t('hcm.scope.confirm') }}
      </a-button>
    </div>
  </section>
</template>

<style scoped>
/* 空成员名称时仍以伪元素展示成员计数标签。 */
.scope-members-label::before {
  content: attr(data-label);
}
</style>
