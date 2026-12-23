<script setup lang="ts">
// 当前账号的每一项办理保留原目录版本。未选择的角色不参与此次修改。
import type { Row } from '../../../directory/model';
import type { Intent } from './editor';

import type { HcmScopeItem } from '#/api';
import type { UserEditor } from '#/api/composables/enterprise-users';

import { computed, onBeforeUnmount, onMounted, ref } from 'vue';

import { $t, useI18n } from '@vben/locales';

import { Alert, Button, Checkbox, Input, Select } from 'ant-design-vue';

import { readHcmAllocations } from '#/api/composables/hcm-allocations';
import { objects } from '#/views/hcm/allocations/scope-form';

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
import { availableRoles, scopeDraft, scopeTarget } from './user-scope';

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
  return value ? formatScopeTime(value, props.view.context) || '—' : '—';
}
/** 墙钟草稿先按本项账套时区还原，再生成一致的显示文本。 */
function entryDate(
  value: string,
  entry: (typeof model.value.allocations)[number],
) {
  const context = entry.view.context;
  const wall = value.length === 16 ? `${value}:00` : value;
  const instant = zonedInstant(wall, context?.timeZone ?? '');
  return instant ? formatScopeTime(instant, context) || '—' : '—';
}
/** 输入旁只显示已获权时区的自然语言名称。 */
function zoneName(context: UserEditor['context']) {
  return context?.timeZone ? zoneLabel(context.timeZone, 'zh-CN') : '—';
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
  <section class="space-y-3 border-t py-4" data-testid="user-scopes">
    <h3 class="font-semibold">{{ t('assignment') }}</h3>
    <Alert
      v-if="contextIssue(view.context)"
      type="warning"
      show-icon
      :message="t('timeZone')"
    />
    <p v-if="origin" class="text-muted-foreground text-sm">
      {{ t('orgSource', { name: origin.name }) }} ·
      {{ t(prefilled ? 'sourceMatched' : 'chooseSource') }}
    </p>
    <p v-if="focusRole && !assignments?.length">
      {{ t(linked ? 'linked' : 'firstGrant') }}
    </p>
    <p v-if="other" class="text-muted-foreground text-sm">
      {{ t('otherAccess') }}
    </p>
    <details
      v-if="previous?.length"
      data-testid="grant-history"
      class="text-sm"
    >
      <summary>{{ t('closedGrants') }}</summary>
      <p v-for="(row, n) in previous" :key="n">
        {{ name(row.roleId) }} ·
        {{ t(periodState(row, view.context?.evaluatedAt || view.evaluatedAt)) }}
        · {{ t('originalUntil') }} {{ date(row.until) }}
        <span v-if="row.revokedAt"> · {{ date(row.revokedAt) }}</span>
      </p>
    </details>
    <div v-for="(row, n) in assignments" :key="n" class="rounded-lg border p-3">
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
        class="mt-2 flex gap-2"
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
          danger
          size="small"
          data-testid="scope-revoke"
          :disabled="pending"
          @click="add('REVOKE', row.roleId)"
        >
          {{ $t('hcm.scope.REVOKE') }}
        </Button>
      </div>
    </div>
    <p
      v-if="!focusRole && !assignments?.length"
      class="text-muted-foreground text-sm"
    >
      {{ t('empty') }}
    </p>
    <p v-if="readOnly" class="text-muted-foreground text-sm">
      {{ t(focusRole ? 'bindFirst' : 'newPerson') }}
    </p>
    <div v-else-if="!focusRole && choices.length > 0" class="flex gap-2">
      <Select
        v-model:value="selected"
        data-testid="user-scope-role"
        class="min-w-0 flex-1"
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
    <Alert
      v-if="issue"
      data-testid="member-scope-issue"
      type="warning"
      show-icon
      :message="t(issue)"
    />
    <!-- 只有组织来源唯一匹配时预填单项，保留手动移除和预览确认。 -->
    <article
      v-for="(entry, n) in model.allocations"
      :key="entry.view.roleId"
      class="space-y-3 rounded-lg border p-3"
    >
      <div class="flex flex-wrap items-center justify-between">
        <h4 class="font-semibold">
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
      <p v-if="entry.action === 'REVOKE'">{{ $t('hcm.scope.revokeHelp') }}</p>
      <template v-else>
        <p class="text-muted-foreground text-sm">
          {{ $t('hcm.scope.memberHelp') }}
        </p>
        <div class="grid gap-3 sm:grid-cols-2">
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
            <div class="flex flex-wrap items-center justify-between">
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
        <p
          v-if="entry.until"
          data-testid="scope-expiry"
          class="text-muted-foreground text-sm"
        >
          {{ t('endsAt') }} · {{ entryDate(entry.until, entry) }}
        </p>
        <p v-if="!entry.view.items?.length">{{ $t('hcm.scope.noLimit') }}</p>
        <div
          v-for="(item, index) in entry.view.items"
          :key="item.id"
          class="space-y-2 border-t pt-3"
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
              class="flex flex-wrap gap-2"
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
              <p class="text-muted-foreground text-sm">
                {{ $t('hcm.scope.dates') }}
              </p>
              <div class="grid grid-cols-2 gap-3">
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
          <p v-else class="text-muted-foreground text-sm">
            {{ $t('hcm.scope.noLimit') }}
          </p>
        </div>
      </template>
    </article>
  </section>
</template>
