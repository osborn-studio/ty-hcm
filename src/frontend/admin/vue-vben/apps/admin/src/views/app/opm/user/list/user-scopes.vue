<script setup lang="ts">
// 当前账号的每一项办理保留原目录版本。未选择的角色不参与此次修改。
import type { Row } from '../../../directory/model';
import type { Intent } from './editor';

import type { HcmScopeItem } from '#/api';
import type { UserEditor } from '#/api/composables/enterprise-users';

import { computed, onBeforeUnmount, onMounted, ref } from 'vue';

import { $t, useI18n } from '@vben/locales';

import { Button, Checkbox, Input, Select } from 'ant-design-vue';

import { readHcmAllocations } from '#/api/composables/hcm-allocations';
import { OsNotice, OsTimeline } from '#/components/os';
import { objects } from '#/views/hcm/allocations/scope-form';

import { useWords } from '../../../directory/words';
import { ambiguousScopeIds } from '../../../permission/role/scope-label';
import {
  contextIssue,
  formatScopeTime,
  wallTime,
  zonedInstant,
} from '../../../permission/role/scope-time';
import { zoneLabel } from '../../../presentation';
import { needsPerson } from './editor';
import { messages } from './editor-messages';
import { endLimit, periodState, prefill } from './member-scope';
import {
  availableRoles,
  markOpened,
  scopeDraft,
  scopeTarget,
} from './user-scope';

const props = defineProps<{
  focusRole?: Row;
  linked?: boolean;
  origin?: Row;
  roles: Row[];
  view: UserEditor;
}>();
const emit = defineEmits<{ denied: []; pending: [value: boolean] }>();
const model = defineModel<Intent>({ required: true });
const { t } = useI18n({ messages, useScope: 'local' });
const w = useWords();
const selected = ref<number | undefined>(props.focusRole?.id);
const pending = ref(false);
const issue = ref('');
let active = true;

// 沿用核准对象集合和稳定键，仅补充选择前可见的组别与待核对状态。
function candidates(item: HcmScopeItem) {
  const ambiguous = ambiguousScopeIds(item);
  return objects(item, false).map((row) => ({
    ...row,
    pending: !!row.id && ambiguous.has(row.id),
  }));
}

// 原身份的现有和预约分配供核对。换绑时只允许为新身份重新选择。
const assignments = computed(() =>
  props.view.assignments?.filter(
    (item) => !props.focusRole || props.focusRole.id === item.roleId,
  ),
);
// 最近的结束记录仅供回顾，不能参与待提交项和当前角色锁定。
const previous = computed(() =>
  props.view.previousAssignments?.filter(
    (row) => !props.focusRole || row.roleId === props.focusRole.id,
  ),
);
const other = computed(
  () =>
    props.focusRole &&
    props.view.assignments?.some((row) => row.roleId !== props.focusRole?.id),
);
const prefilled = ref(false);
const readOnly = computed(() =>
  model.value.identity
    ? !(needsPerson(model.value.identity) && model.value.personKey)
    : !props.view.account?.personKey || props.view.account.status !== 'NORMAL',
);
const choices = computed(() =>
  availableRoles(
    props.roles,
    model.value.allocations.map((item) => item.view.roleId ?? 0),
  ),
);
function name(id?: number) {
  return props.roles.find((r) => r.id === id)?.name ?? t('hiddenRole');
}

// 避免同一角色重复提交。GetAllocation 只读，不在这里先行办理。
async function add(action: 'ASSIGN' | 'REVOKE', roleId = selected.value) {
  if (
    !roleId ||
    pending.value ||
    readOnly.value ||
    !choices.value.some((row) => row.value === roleId)
  )
    return;
  pending.value = true;
  emit('pending', true);
  issue.value = '';
  const userId = scopeTarget(props.view.account, model.value.identity);
  try {
    const view = await readHcmAllocations({ roleId, userId });
    if (
      !active ||
      userId !== scopeTarget(props.view.account, model.value.identity)
    )
      return;
    if (
      view.roleId !== roleId ||
      (view.userId ?? 0) !== userId ||
      view.guardVersion !== props.view.guardVersion
    ) {
      issue.value = 'stale';
      return;
    }
    if (
      props.focusRole &&
      action === 'ASSIGN' &&
      !view.items?.some((item) => objects(item, false).length)
    ) {
      issue.value = 'noCeiling';
      return;
    }
    // 两次读取的时区必须相符，阻止依赖该时间的草稿回显。
    if (contextIssue(props.view.context, view.context)) {
      issue.value = 'timeZone';
      return;
    }
    const draft = scopeDraft(view, action);
    prefilled.value = !!props.focusRole && prefill(draft, props.origin);
    // 现有分配和成员入口带出的表单，没改过就不算更改。撤回和新选角色都算。
    if (action === 'ASSIGN' && (props.focusRole || view.assigned))
      markOpened(draft);
    model.value.allocations.push(draft);
    selected.value = props.focusRole?.id;
  } catch (error) {
    if (!active) return;
    const code = Number((error as { code?: number }).code);
    if (code === 401) emit('denied');
    if (code === 409) issue.value = 'stale';
    else if (code === 403) issue.value = 'scopeDenied';
    else issue.value = code === 404 ? 'scopeHidden' : 'scopeFailed';
  } finally {
    pending.value = false;
    emit('pending', false);
  }
}
// 成员入口已确定角色和账号，首次进入只读一次上限。返回预览不重置手动选择。
onMounted(() => {
  if (
    props.focusRole &&
    !assignments.value?.length &&
    model.value.allocations.length === 0
  )
    void add('ASSIGN', props.focusRole.id);
});
function applyLimit(entry: (typeof model.value.allocations)[number]) {
  const end = endLimit(entry);
  const zone = entry.view.context?.timeZone ?? '';
  if (end) {
    entry.useLimit = true;
    entry.until = wallTime(new Date(end).toISOString(), zone);
  }
}
function date(value?: string) {
  if (!value) return w('none');
  return formatScopeTime(value, props.view.context) || w('unread');
}
// 已到期和已撤销的分配按原来的先后列出，原定截止和撤销时间都写。
const ended = computed(() => {
  const now = props.view.context?.evaluatedAt || props.view.evaluatedAt;
  return (previous.value ?? []).map((row, key) => ({
    key,
    note: [
      `${t('originalUntil')} ${date(row.until)}`,
      ...(row.revokedAt ? [date(row.revokedAt)] : []),
    ].join(' · '),
    text: name(row.roleId),
    time: t(periodState(row, now)),
  }));
});
/** 墙钟草稿先按本项账套时区还原，再生成一致的显示文本。 */
function entryDate(
  value: string,
  entry: (typeof model.value.allocations)[number],
) {
  const context = entry.view.context;
  const wall = value.length === 16 ? `${value}:00` : value;
  const instant = zonedInstant(wall, context?.timeZone ?? '');
  return (instant && formatScopeTime(instant, context)) || w('unread');
}
/** 输入旁只显示已获权时区的自然语言名称。 */
function zoneName(context: UserEditor['context']) {
  return context?.timeZone ? zoneLabel(context.timeZone, 'zh-CN') : w('unread');
}
/** 截止标签保持单行，避免格式化工具改变输入旁结构。 */
function endLabel(entry: (typeof model.value.allocations)[number]) {
  return `${$t('hcm.scope.requestUntil')} * · ${zoneName(entry.view.context)}`;
}
onBeforeUnmount(() => {
  active = false;
});
</script>
<template>
  <section class="scopes" data-testid="user-scopes">
    <h3>{{ t('assignment') }}</h3>
    <OsNotice v-if="contextIssue(view.context)" kind="warn">
      {{ t('timeZone') }}
    </OsNotice>
    <p v-if="origin" class="scope-note">
      {{ t('orgSource', { name: origin.name }) }} ·
      {{ t(prefilled ? 'sourceMatched' : 'chooseSource') }}
    </p>
    <p v-if="focusRole && !assignments?.length">
      {{ t(linked ? 'linked' : 'firstGrant') }}
    </p>
    <p v-if="other" class="scope-note">
      {{ t('otherAccess') }}
    </p>
    <details v-if="previous?.length" data-testid="grant-history">
      <summary>{{ t('closedGrants') }}</summary>
      <OsTimeline :label="t('closedGrants')" :rows="ended" />
    </details>
    <div v-for="(row, n) in assignments" :key="n" class="scope-card">
      <p>
        {{ name(row.roleId) }} ·
        {{ t(periodState(row, view.context?.evaluatedAt || view.evaluatedAt)) }}
        · {{ date(row.from) }} – {{ t('originalUntil') }} {{ date(row.until) }}
      </p>
      <p v-if="row.revokedAt">
        {{
          t(
            periodState(row, view.context?.evaluatedAt || view.evaluatedAt) ===
              'revokedGrant'
              ? 'revokedGrant'
              : 'scheduled',
          )
        }}
        · {{ date(row.revokedAt) }}
      </p>
      <div
        v-if="
          !model.identity &&
          !readOnly &&
          choices.some((option) => option.value === row.roleId)
        "
        class="scope-actions"
      >
        <Button
          size="small"
          data-testid="scope-edit"
          :disabled="pending"
          @click="add('ASSIGN', row.roleId)"
        >
          {{ t('assign') }}
        </Button>
        <Button
          size="small"
          data-testid="scope-revoke"
          :disabled="pending"
          @click="add('REVOKE', row.roleId)"
        >
          {{ $t('hcm.scope.REVOKE') }}
        </Button>
      </div>
    </div>
    <p v-if="!focusRole && !assignments?.length" class="scope-note">
      {{ t('empty') }}
    </p>
    <p v-if="readOnly" class="scope-note">
      {{ t(focusRole ? 'bindFirst' : 'newPerson') }}
    </p>
    <div v-else-if="!focusRole && choices.length > 0" class="scope-pick">
      <Select
        v-model:value="selected"
        data-testid="user-scope-role"
        :disabled="!!focusRole || pending"
        :options="choices"
        show-search
        option-filter-prop="label"
        :placeholder="$t('hcm.scope.pickRole')"
      />
      <Button
        data-testid="user-scope-add"
        :disabled="!selected"
        :loading="pending"
        @click="add('ASSIGN')"
      >
        {{ t('addRole') }}
      </Button>
    </div>
    <Button
      v-else-if="
        focusRole &&
        !assignments?.length &&
        model.allocations.length === 0 &&
        !pending &&
        !readOnly &&
        issue !== 'stale'
      "
      @click="add('ASSIGN')"
    >
      {{ t('reloadScope') }}
    </Button>
    <OsNotice v-if="issue" data-testid="member-scope-issue" kind="bad">
      {{ t(issue) }}
    </OsNotice>
    <!-- 只有组织来源唯一匹配时预填单项，保留手动移除和预览确认。 -->
    <article
      v-for="(entry, n) in model.allocations"
      :key="entry.view.roleId"
      class="scope-card"
    >
      <div class="scope-head">
        <h4>
          {{ entry.view.roleName || name(entry.view.roleId) }} ·
          {{ $t(`hcm.scope.${entry.action}`) }}
        </h4>
        <Button
          size="small"
          type="link"
          @click="model.allocations.splice(n, 1)"
        >
          {{ t('remove') }}
        </Button>
      </div>
      <OsNotice v-if="entry.action === 'REVOKE'" kind="warn">
        {{ $t('hcm.scope.revokeHelp') }}
      </OsNotice>
      <template v-else>
        <p class="scope-note">
          {{ $t('hcm.scope.memberHelp') }}
        </p>
        <div class="scope-period">
          <div>
            <p>
              {{ $t('hcm.scope.start') }} · {{ zoneName(entry.view.context) }}
            </p>
            <Input
              v-model:value="entry.from"
              data-testid="user-scope-from"
              type="datetime-local"
              step="1"
            />
          </div>
          <div>
            <div class="scope-head">
              <span>{{ endLabel(entry) }}</span>
              <Button
                type="link"
                size="small"
                data-testid="use-scope-limit"
                :disabled="!endLimit(entry)"
                @click="applyLimit(entry)"
              >
                {{ t('useLimit') }}
              </Button>
            </div>
            <Input
              v-model:value="entry.until"
              data-testid="user-scope-until"
              type="datetime-local"
              step="1"
            />
          </div>
        </div>
        <p v-if="entry.until" data-testid="scope-expiry" class="scope-note">
          {{ t('endsAt') }} · {{ entryDate(entry.until, entry) }}
        </p>
        <p v-if="!entry.view.items?.length">{{ $t('hcm.scope.noLimit') }}</p>
        <div
          v-for="(item, index) in entry.view.items"
          :key="item.id"
          class="scope-item"
        >
          <p>
            {{ item.name }} · {{ $t('hcm.scope.ceilingUntil') }}
            {{ date(item.until) }}
          </p>
          <template
            v-if="entry.groups[index] && objects(item, false).length > 0"
          >
            <Checkbox.Group
              v-model:value="entry.groups[index]!.ids"
              class="scope-actions"
            >
              <Checkbox
                v-for="object in candidates(item)"
                :key="object.id"
                :disabled="object.pending"
                :value="object.id"
                :data-object="object.id"
              >
                {{ object.name }}
                <span v-if="object.group"> · {{ object.group }}</span>
                <span v-if="object.pending">
                  {{ ` · ${$t('hcm.personal.pending')}` }}
                </span>
              </Checkbox>
            </Checkbox.Group>
            <template v-if="entry.groups[index]!.ids.length > 0">
              <p class="scope-note">{{ $t('hcm.scope.dates') }}</p>
              <div class="scope-dates">
                <Input
                  v-model:value="entry.groups[index]!.dateFrom"
                  type="date"
                  :aria-label="$t('hcm.scope.dateFrom')"
                />
                <Input
                  v-model:value="entry.groups[index]!.dateTo"
                  type="date"
                  :aria-label="$t('hcm.scope.dateTo')"
                />
              </div>
            </template>
          </template>
          <p v-else class="scope-note">
            {{ $t('hcm.scope.noLimit') }}
          </p>
        </div>
      </template>
    </article>
  </section>
</template>
<style scoped>
.scopes,
.scope-card,
.scope-item {
  display: grid;
  gap: var(--os-s3);
  min-width: 0;
  overflow-wrap: anywhere;
}

.scopes {
  padding: var(--os-s4) 0;
  border-top: var(--os-bw) solid var(--os-line);

  & h3,
  & h4,
  & p {
    margin: 0;
  }

  & h3,
  & h4 {
    font-weight: var(--os-w-bold);
  }

  & summary {
    min-height: 28px;
    font-size: var(--os-t-sm);
    cursor: pointer;

    @media (width <= 760px) {
      min-height: 44px;
      line-height: 44px;
    }
  }
}

/* 一份现有分配或一份草稿一张卡。 */
.scope-card {
  padding: var(--os-s3);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-md);
}

.scope-item {
  padding-top: var(--os-s3);
  border-top: var(--os-bw) solid var(--os-line);
}

.scope-note {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.scope-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
}

/* 名称在左，移除或快捷动作在右。 */
.scope-head {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s1);
  align-items: center;
  justify-content: space-between;
}

/* 选择框占满，按钮保持原宽。 */
.scope-pick {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: var(--os-s2);
}

/* 起止各占一行，时区和「至上限」不会被挤断。 */
.scope-period {
  display: grid;
  gap: var(--os-s3);
}

.scope-dates {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--os-s3);
}
</style>
