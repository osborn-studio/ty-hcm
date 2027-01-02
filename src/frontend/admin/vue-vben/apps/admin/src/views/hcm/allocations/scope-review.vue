<script lang="ts" setup>
// 本组件只复核调用方提供的冻结差异，不读取或提交任何后端数据。
import type { HcmAllocationImpact, HcmAllocationInput } from '#/api';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { OsFacts, OsNotice, OsStatus } from '#/components/os';

import MomentText from './moment-text.vue';
import { countText, validCount } from './show';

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

/** 已知动作使用约定翻译，未知动作写没有记录。 */
function actionText(value?: string): string {
  return isAction(value) ? $t(`hcm.scope.${value}`) : $t('os.none');
}

/** 两边都完整时才逐条比较，另一边没有的标出来。 */
function compare(own?: string[], other?: string[]) {
  const known = Array.isArray(own) && Array.isArray(other);
  return (own ?? []).map((text) => ({
    changed: known && !other.includes(text),
    text,
  }));
}

// 改前改后两栏。改前多出来的会收回，改后多出来的是新增。
const sides = computed(() => [
  {
    key: 'before',
    mark: $t(
      `osAccess.hcm.scope${props.input.action === 'REVOKE' ? 'Taken' : 'Gone'}`,
    ),
    rows: compare(props.impact.before, props.impact.after),
    title: $t('hcm.scope.before'),
  },
  {
    key: 'after',
    mark: $t('osAccess.hcm.scopeFresh'),
    rows: compare(props.impact.after, props.impact.before),
    title: $t('hcm.scope.after'),
  },
]);

// 收回分配，或原范围有任何一条不再保留时，先写清影响。
const effect = computed(() => {
  const { action } = props.input;
  const gone = sides.value[0]?.rows.some((row) => row.changed);
  if (!isAction(action) || (action !== 'REVOKE' && !gone)) return '';
  return $t(`osAccess.hcm.scopeEffect${action}`);
});

// 确认按钮写动作和对象，未知动作保留原文字且不可点。
const confirmText = computed(() => {
  const { action } = props.input;
  return isAction(action)
    ? $t(`osAccess.hcm.scopeConfirm${action}`)
    : $t('hcm.scope.confirm');
});

// 身份、影响数量、原因和授权时刻均只读展示。
const facts = computed(() => [
  { key: 'role', label: $t('hcm.scope.role'), value: props.impact.roleName },
  ...(hasSubject.value
    ? [
        {
          key: 'member',
          label: $t('hcm.scope.member'),
          value: props.subject,
        },
      ]
    : []),
  ...(['members', 'rules', 'tasks'] as const).map((key) => ({
    key,
    label: $t(`hcm.scope.${key}`),
    value: countText(props.impact[key]),
  })),
  { key: 'start', label: $t('hcm.scope.start') },
  { key: 'end', label: $t('hcm.scope.end') },
  { key: 'reason', label: $t('hcm.scope.reason'), value: props.input.reason },
]);

/** 处理确认时再次检查门禁，禁止绕过按钮状态发送事件。 */
function handleConfirm(): void {
  // 只有完整且未在等待中的冻结预览可以回传确认。
  if (ready.value) emit('confirm');
}
</script>

<template>
  <section aria-live="polite" class="scope-review">
    <header>
      <h2>{{ $t('hcm.scope.review') }}</h2>
      <p>
        {{ actionText(props.input.action) }} ·
        {{ props.impact.roleName || $t('os.none') }}
      </p>
    </header>

    <!-- 有范围会被收回时，后果写在最前面。 -->
    <OsNotice v-if="effect" kind="warn">{{ effect }}</OsNotice>

    <!-- 前后完整条件逐条对照，空集合明确解释为空数据范围。 -->
    <div class="scope-review-sides">
      <section v-for="side in sides" :key="side.key" :data-side="side.key">
        <h3>{{ side.title }}</h3>
        <p v-if="side.rows.length === 0" data-scope-empty>
          {{ $t('hcm.scope.none') }}
        </p>
        <ul v-else>
          <li v-for="(row, index) in side.rows" :key="`${side.key}-${index}`">
            <span>{{ row.text }}</span>
            <OsStatus
              v-if="row.changed"
              :kind="side.key === 'before' ? 'warn' : 'note'"
            >
              {{ side.mark }}
            </OsStatus>
          </li>
        </ul>
      </section>
    </div>

    <!-- 身份、数量和时刻。原始时刻留在标签里供核对。 -->
    <OsFacts :rows="facts">
      <template #start>
        <MomentText :empty="$t('hcm.scope.now')" :value="props.impact.from" />
      </template>
      <template #end><MomentText :value="props.impact.until" /></template>
    </OsFacts>

    <!-- 每个显式日期组独立成行，不展示事项或对象的内部标识。 -->
    <section v-if="dateChoices.length > 0">
      <h3>{{ $t('hcm.scope.dates') }}</h3>
      <div v-for="(choice, index) in dateChoices" :key="index" data-scope-date>
        <OsFacts
          :rows="[
            {
              key: 'from',
              label: $t('hcm.scope.dateFrom'),
              value: choice.dateFrom,
            },
            { key: 'to', label: $t('hcm.scope.dateTo'), value: choice.dateTo },
          ]"
        />
      </div>
    </section>

    <!-- 取消和返回始终可用，确认只在预览完整时可点。 -->
    <div class="scope-review-actions">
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
        {{ confirmText }}
      </a-button>
    </div>
  </section>
</template>

<style scoped>
.scope-review {
  display: grid;
  gap: var(--os-s4);
  font-size: var(--os-t-md);
  line-height: var(--os-lh);
  color: var(--os-ink);
}

.scope-review h2 {
  margin: 0;
  font-size: var(--os-t-lg);
  font-weight: var(--os-w-bold);
}

.scope-review h3 {
  margin: 0;
  font-weight: var(--os-w-bold);
}

.scope-review p {
  margin: 0;
  color: var(--os-ink-2);
}

/* 侧栏宽度不够两栏时自动上下排。 */
.scope-review-sides {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 240px), 1fr));
  gap: var(--os-s3);
}

.scope-review-sides > section {
  min-width: 0;
  padding: var(--os-s3) var(--os-s4);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-md);
}

.scope-review-sides ul {
  padding: 0;
  margin: 0;
  list-style: none;
}

/* 每条范围一行文字，变化标记紧跟在下面。 */
.scope-review-sides li {
  display: grid;
  gap: var(--os-s1);
  padding: var(--os-s2) 0;
  font-size: var(--os-t-sm);
  overflow-wrap: anywhere;
}

.scope-review-sides li + li,
[data-scope-date] + [data-scope-date] {
  border-top: var(--os-bw) solid var(--os-line);
}

.scope-review-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
}
</style>
