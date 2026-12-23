<script setup lang="ts">
// 直授与角色成员分配分别保存。先按原请求核对影响，确认前不会写入授权。
import type {
  AccessPanel,
  DirectChange,
  DirectRecord,
} from '#/api/composables/enterprise-access';

import { computed, onBeforeUnmount, ref, watch } from 'vue';

import { useI18n } from '@vben/locales';

import { Alert, Button, Input, Select, Tag } from 'ant-design-vue';

import { enterpriseAccess } from '#/api/composables/enterprise-access';

import { useReview } from '../permission/role/review';
import { compareInstant } from '../permission/role/scope-time';
import { zoneLabel } from '../presentation';
import Dimensions from './dimensions.vue';
import {
  closeIntent,
  directChange,
  directItems,
  directObjects,
  directTarget,
  initialGrant,
  revocable,
  timeLabel,
} from './direct';
import { messages } from './messages';
import { focusReason, trimReason } from './reason';

const props = defineProps<{ panel: AccessPanel; writable: boolean }>();

const emit = defineEmits<{
  cancel: []; // 由当前权限抽屉统一确认
  denied: [];
  pending: [value: boolean];
  saved: [];
}>();

// 直授与成员抽屉可以嵌套，只操作本层。
const reasonLabel = ref<HTMLElement>();

const { t, locale } = useI18n({ messages, useScope: 'local' });
// 使用已核验的账套时区，按当前界面语言解释。
const inputZone = computed(() =>
  zoneLabel(props.panel.timeZone ?? '', locale?.value ?? 'zh-CN'),
);
const form = ref(initialGrant());

// 事项与申请共用核对结果。选项保留稳定键，不能用原子动作替代业务名称。
const choices = computed(() => directItems(props.panel));
const itemOptions = computed(() =>
  choices.value.map(({ item, disabled }) => ({
    label: [item.name, disabled && t('hcm.personal.pending')]
      .filter(Boolean)
      .join(' · '),
    value: item.id,
    disabled,
  })),
);
const selected = computed(() =>
  choices.value.find((row) => row.item.id === form.value.itemId),
);
const item = computed(() => selected.value?.item);
// 禁选说明和工资组只使用既有语言资源和本次目录，不把内部号补成名称。
const options = computed(() =>
  directObjects(item.value).map((row) => ({
    label: [row.name, row.group, row.disabled && t('hcm.personal.pending')]
      .filter(Boolean)
      .join(' · '),
    value: row.id,
    disabled: row.disabled,
  })),
);
// 已移出候选的值不可交给选择器兜底展示内部键，保留其他输入供重新选择。
const visibleItem = computed({
  get: () => item.value?.id ?? '',
  set: (id: string) => {
    form.value.itemId = id;
  },
});
const visibleObject = computed({
  get: () =>
    options.value.find((row) => row.value === form.value.objectId)?.value ?? '',
  set: (id: string) => {
    form.value.objectId = id;
  },
});
const record = computed(() =>
  props.panel.direct?.find((row) => row.id === form.value.recordId),
);
// 事项切换后清除上一项选中的对象，防止同名对象被默认沿用。
watch(
  () => form.value.itemId,
  () => {
    form.value.objectId = '';
  },
);

// 新增取申请截止，撤销回显的是原记录的截止与效果。
function expectedImpact(input: DirectChange) {
  if (input.action !== 'REVOKE') {
    const target = directTarget(props.panel, input);
    if (!target) return;
    return {
      ...target,
      effect: input.action === 'DENY' ? 'DENY' : 'ALLOW',
      until: input.until,
    };
  }
  // 撤销只接受本面板唯一且版本相同的原单。
  const matches = props.panel.direct?.filter(
    (row) => row.id === input.recordId,
  );
  const original = matches?.length === 1 ? matches[0] : undefined;
  if (original && original.version === input.recordVersion) return original;
}

// 即时不接受固定起点，固定时刻按完整精度比较同一瞬间。
function startMatches(from?: string, actual?: string) {
  return from
    ? compareInstant(actual, from) === 0
    : actual === undefined || actual === '';
}

// 只关注本次所选事项和对象。撤销沿用原单及其版本，不依赖新增候选。
const source = computed(() =>
  form.value.action === 'REVOKE'
    ? undefined
    : directTarget(props.panel, form.value)?.source,
);
let generation = 0;

// 直授批准签名包含原快照版本，预览响应不能替换原版本。
async function prepare(input: DirectChange) {
  const current = generation;
  const result = await enterpriseAccess.PreviewDirect(input);
  const expected = expectedImpact(input);
  // 仅新增和拒绝从获准目录取名称，撤销仍按原单及其版本核对。
  const checked =
    result.action === input.action &&
    !!result.objectName &&
    !!result.itemName &&
    !!expected?.effect &&
    result.effect === expected.effect &&
    (input.action === 'REVOKE' ||
      (result.itemName === expected.itemName &&
        result.objectName === expected.objectName)) &&
    startMatches(input.from, result.from) &&
    compareInstant(result.until, expected.until) === 0;
  // 预览协议没有组别，展示从原申请稳定键唯一定位的获权组，绝不回写。
  const group = expected && 'group' in expected ? expected.group : undefined;
  return {
    ...result,
    checked,
    group,
    current,
    guardVersion: input.guardVersion,
  };
}
const { busy, clear, confirm, impact, issue, preview } = useReview({
  preview: prepare,
  apply: enterpriseAccess.ApplyDirect,
  valid: (result) => result.checked && result.current === generation,
  denied: () => emit('denied'),
  saved: () => emit('saved'),
});
// 目录恢复原样也必须重新预览。已提交的请求只按原单核对，不重新选动作。
watch(
  source,
  () => {
    generation++;
    if (impact.value?.checked && !busy.value && !issue.value)
      issue.value = 'blocked';
  },
  { flush: 'sync' },
);
const canConfirm = computed(
  () => impact.value?.checked && issue.value !== 'blocked',
);

// 仅暴露草稿意图和原单待核状态，不向外传递请求内容。
defineExpose({
  closing: () => closeIntent(form.value, busy.value),
  awaitingReceipt: computed(() => issue.value === 'retry'),
});
watch(busy, (value) => emit('pending', value), { flush: 'sync' });
onBeforeUnmount(() => clear());

// 撤销必须重新填写原因，不能沿用尚未保存的草稿。
function choose(target?: DirectRecord) {
  if (busy.value || impact.value || !props.writable || issue.value === 'stale')
    return;
  clear();
  form.value = initialGrant();
  if (target?.id && revocable(target)) {
    form.value.action = 'REVOKE';
    form.value.recordId = target.id;
  }
}

// 核准事项和对象由只读目录校验，预览后冻结全部字段。
function next() {
  if (!props.writable || busy.value || impact.value) return;
  const request = directChange(props.panel, form.value);
  if (!request) {
    issue.value = 'invalid';
    // 其他字段无效时不将焦点错误地移入原因。
    const value = trimReason(form.value.reason);
    if (!value || [...value].length > 500) void focusReason(reasonLabel.value);
    return;
  }
  void preview(request);
}
</script>

<template>
  <section class="space-y-3">
    <h3 class="font-semibold">{{ t('record') }}</h3>
    <p v-if="!panel.direct?.length" class="text-muted-foreground">
      {{ t('noRows') }}
    </p>
    <article
      v-for="entry in panel.direct"
      :key="entry.id"
      class="space-y-1 border-b pb-2 text-sm"
      data-testid="direct-record"
    >
      <div class="flex flex-wrap items-center gap-1">
        <Tag :color="entry.effect === 'DENY' ? 'red' : 'blue'">
          {{ t(entry.effect || 'unknown') }}
        </Tag>
        {{ entry.itemName }} · {{ entry.objectName }} ·
        {{ t(entry.status || 'unknown') }}
        <Button
          v-if="writable && revocable(entry) && !impact"
          type="link"
          size="small"
          danger
          data-testid="direct-revoke"
          :disabled="busy || issue === 'stale'"
          @click="choose(entry)"
        >
          {{ t('REVOKE') }}
        </Button>
      </div>
      <p>
        {{ t('from') }} · {{ timeLabel(entry.from, locale, panel.timeZone) }}
      </p>
      <p>
        {{ t('originalUntil') }} ·
        {{ timeLabel(entry.until, locale, panel.timeZone) }}
      </p>
      <p>
        {{ t('dates') }} · {{ entry.dateFrom || '—' }} –
        {{ entry.dateTo || '—' }} ·
        {{ zoneLabel(panel.timeZone ?? '', locale ?? 'zh-CN') }}
      </p>
      <p class="break-words">{{ t('reason') }} · {{ entry.reason }}</p>
      <p v-if="entry.revokedAt">
        {{ t(entry.status === 'REVOKED' ? 'REVOKED' : 'scheduled') }} ·
        {{ timeLabel(entry.revokedAt, locale, panel.timeZone) }} ·
        {{ entry.revokeReason }}
      </p>
    </article>
    <Alert v-if="!writable" :message="t('self')" type="info" />
    <template v-else>
      <!-- 个人允许与明确拒绝均只能选择一条核准事项、一个对象。 -->
      <fieldset
        v-if="!impact"
        class="space-y-3"
        :disabled="busy || issue === 'stale'"
      >
        <h3 class="font-semibold">{{ t('direct') }}</h3>
        <div v-if="record" class="space-y-2">
          <p>
            {{ t('REVOKE') }} · {{ record.itemName }} ·
            {{ record.objectName }}
          </p>
          <Alert show-icon type="warning" :message="t('revokeNote')" />
          <label class="block">
            <span>{{ t('revokeTime') }} · {{ inputZone }}</span>
            <Input
              v-model:value="form.revokeAt"
              type="datetime-local"
              data-testid="direct-revoke-at"
            />
          </label>
          <Button data-testid="direct-cancel" @click="choose()">
            {{ t('cancel') }}
          </Button>
        </div>
        <template v-else>
          <div class="grid gap-3 sm:grid-cols-3">
            <label>
              <span>{{ t('mode') }}</span>
              <Select
                v-model:value="form.action"
                data-testid="direct-action"
                class="w-full"
                :disabled="busy || issue === 'stale'"
                :options="
                  ['GRANT', 'DENY'].map((value) => ({ label: t(value), value }))
                "
              />
            </label>
            <label>
              <span>{{ t('item') }}</span>
              <Select
                v-model:value="visibleItem"
                data-testid="direct-item"
                class="w-full"
                :disabled="busy || issue === 'stale'"
                :options="itemOptions"
              />
            </label>
            <label>
              <span>{{ t('object') }}</span>
              <Select
                v-model:value="visibleObject"
                data-testid="direct-object"
                class="w-full"
                :disabled="
                  !item || selected?.disabled || busy || issue === 'stale'
                "
                :options="options"
              />
            </label>
          </div>
          <Dimensions :item="item" :ids="[form.objectId]" />
          <Alert
            v-if="form.action === 'DENY'"
            :message="t('denyNote')"
            type="warning"
            show-icon
          />
          <!-- 时刻和按账套日历核验的业务日分别输入。 -->
          <div class="grid gap-3 sm:grid-cols-2">
            <label>
              <span>{{ t('from') }} · {{ inputZone }}</span>
              <Input
                v-model:value="form.from"
                data-testid="direct-from"
                type="datetime-local"
                step="1"
              />
              <span class="text-muted-foreground text-xs">{{
                t('today')
              }}</span>
            </label>
            <label>
              <span>{{ t('until') }} · {{ inputZone }}</span>
              <Input
                v-model:value="form.until"
                data-testid="direct-until"
                required
                type="datetime-local"
                step="1"
              />
            </label>
          </div>
          <p>
            {{ t('dates') }} ·
            {{ zoneLabel(panel.timeZone ?? '', locale ?? 'zh-CN') }}
          </p>
          <div class="grid gap-3 sm:grid-cols-2">
            <label>
              <span>{{ t('dateFrom') }}</span>
              <Input
                v-model:value="form.dateFrom"
                data-testid="direct-date-from"
                type="date"
                required
            /></label>
            <label>
              <span>{{ t('dateTo') }}</span>
              <Input
                v-model:value="form.dateTo"
                data-testid="direct-date-to"
                type="date"
                required
            /></label>
          </div>
        </template>
        <label ref="reasonLabel" class="block">
          <span>{{ t('reason') }}</span>
          <Input.TextArea
            :rows="2"
            v-model:value="form.reason"
            class="scroll-mb-24"
            data-testid="direct-reason"
            @focus="focusReason(reasonLabel)"
            required
        /></label>
      </fieldset>
      <!-- 预览和模拟独立展示，确认仍发送原文。 -->
      <section
        v-else-if="canConfirm"
        data-testid="direct-impact"
        class="space-y-2 rounded-md border p-3"
      >
        <h3 class="font-semibold">{{ t('impact') }} · {{ t(form.action) }}</h3>
        <p>
          {{ impact.itemName }} · {{ impact.objectName }} ·
          <span v-if="impact.group">{{ impact.group }} · </span>
          {{ t(impact.effect || 'unknown') }}
        </p>
        <p v-if="record">
          {{ t('revokeTime') }} ·
          {{
            impact.from
              ? timeLabel(impact.from, locale, panel.timeZone)
              : t('immediately')
          }}
        </p>
        <!-- 新增与拒绝分列起点和申请截止：即时写确认后生效，预约写实际起点，截止不含端点。 -->
        <p v-else>
          {{ t('from') }} ·
          {{
            impact.from
              ? timeLabel(impact.from, locale, panel.timeZone)
              : t('immediately')
          }}
        </p>
        <p v-if="!record">
          {{ t('until') }} ·
          {{ timeLabel(impact.until, locale, panel.timeZone) }}
        </p>
        <p v-if="!record">
          {{ t('dates') }} · {{ form.dateFrom }} – {{ form.dateTo }} ·
          {{ zoneLabel(panel.timeZone ?? '', locale ?? 'zh-CN') }}
        </p>
        <p>
          {{ t('affected') }} {{ impact.affected ?? '0' }} · {{ t('tasks') }}
          {{ impact.tasks ?? '0' }}
        </p>
        <p>{{ t('reason') }} · {{ form.reason }}</p>
      </section>
      <Alert
        v-if="issue"
        data-testid="direct-issue"
        class="scroll-mb-24"
        show-icon
        type="error"
        :message="t(issue)"
      />
      <div
        data-testid="direct-actions"
        class="bg-card sticky bottom-0 z-10 flex shrink-0 justify-end gap-2 border-t py-3"
      >
        <Button
          v-if="!impact"
          data-testid="direct-dismiss"
          :disabled="busy"
          @click="emit('cancel')"
        >
          {{ t('cancel') }}
        </Button>
        <Button
          v-if="!impact"
          data-testid="direct-preview"
          type="primary"
          :loading="busy"
          :disabled="issue === 'stale'"
          @click="next"
        >
          {{ t('preview') }}
        </Button>
        <!-- 核对不通过可退回原草稿，已提交但结果未知时只能按原请求重试。 -->
        <Button
          v-if="impact && (!issue || issue === 'blocked')"
          :disabled="busy"
          data-testid="direct-back"
          @click="clear()"
        >
          {{ t('back') }}
        </Button>
        <Button
          v-if="canConfirm"
          data-testid="direct-confirm"
          :loading="busy"
          type="primary"
          @click="canConfirm && confirm()"
        >
          {{ t('confirm') }}
        </Button>
      </div>
    </template>
  </section>
</template>
