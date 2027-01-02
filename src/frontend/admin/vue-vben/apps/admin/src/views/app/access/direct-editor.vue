<script setup lang="ts">
// 直授与角色成员分配分别保存。先按原请求核对影响，确认前不会写入授权。
import type {
  AccessPanel,
  DirectChange,
  DirectRecord,
} from '#/api/composables/enterprise-access';

import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue';

import { $t, useI18n } from '@vben/locales';

import { Button, Input, Select } from 'ant-design-vue';

import { enterpriseAccess } from '#/api/composables/enterprise-access';
import { OsFacts, OsNotice, useSeen } from '#/components/os';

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
} from './direct';
import DirectRecords from './direct-records.vue';
import DirectWarning from './direct-warning.vue';
import { timeText } from './display';
import GrantFacts from './grant-facts.vue';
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
// 表单标题，开始撤销或取消撤销时焦点回到这里。
const formTitle = ref<HTMLElement>();

const { t, locale } = useI18n({ messages, useScope: 'local' });
const language = computed(() => locale?.value ?? 'zh-CN');
// 使用已核验的账套时区，按当前界面语言解释。
const inputZone = computed(() =>
  zoneLabel(props.panel.timeZone ?? '', language.value),
);
const form = ref(initialGrant());
// 上一份申请只存为待核，还没有生效。开始下一份办理时撤下提示。
const held = ref(false);
// 表单清空后变长，把提示移到眼前。
const heldNotice = useSeen(held);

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
  held: () => {
    form.value = initialGrant();
    held.value = true;
  },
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

/** 按账套时区写时间，前面带上这个时间的意思。 */
function named(label: string, value?: string, blank = '') {
  const text = timeText(value, language.value, props.panel.timeZone) || blank;
  return text && `${t(label)} · ${text}`;
}

// 要撤销的原记录，填写撤销理由前先看清是哪一条。
const original = computed(() => ({
  can: `${t(record.value?.effect || 'unknown')} · ${record.value?.itemName}`,
  reason: record.value?.reason ?? '',
  until: named('originalUntil', record.value?.until),
  who: record.value?.objectName,
}));

// 正在拒绝的事项和范围。没选全时不列来源，避免说成没有其他来源。
const blocking = computed(() => {
  const target = directTarget(props.panel, form.value);
  return {
    itemId: target && form.value.itemId,
    itemName: target?.itemName,
    objectId: target && form.value.objectId,
    objectName: target?.objectName,
  };
});

// 确认前的完整内容。起点没填表示确认后立即生效，撤销写原定截止。
const review = computed(() => {
  const value = impact.value;
  const revoking = form.value.action === 'REVOKE';
  const { dateFrom, dateTo, reason } = form.value;
  return {
    can: `${t(value?.effect || 'unknown')} · ${value?.itemName}`,
    days: revoking ? undefined : `${dateFrom} – ${dateTo} · ${inputZone.value}`,
    from: named(
      revoking ? 'revokeTime' : 'from',
      value?.from,
      value?.from ? '' : t('immediately'),
    ),
    reason,
    until: named(revoking ? 'originalUntil' : 'until', value?.until),
    who: [value?.objectName, value?.group].filter(Boolean).join(' · '),
  };
});

// 影响的人数和在途事项。后端没给就写「没有记录」，不当成 0。
const counts = computed(() => [
  { key: 'affected', label: t('affected'), value: impact.value?.affected },
  { key: 'tasks', label: t('tasks'), value: impact.value?.tasks },
]);

// 确认按钮写清正在确认什么。
const confirmText = computed(() => {
  if (form.value.action === 'REVOKE') return 'osAccess.access.confirmRevoke';
  if (form.value.action === 'DENY') return 'osAccess.access.confirmDeny';
  return 'osAccess.access.confirmGrant';
});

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
  held.value = false;
  form.value = initialGrant();
  if (target?.id && revocable(target)) {
    form.value.action = 'REVOKE';
    form.value.recordId = target.id;
  }
  void showForm();
}

// 记录多的时候表单在很下面，把它移到眼前，键盘也从这里继续。
async function showForm() {
  await nextTick();
  formTitle.value?.focus({ preventScroll: true });
  formTitle.value?.scrollIntoView?.({ block: 'start' });
}

// 核准事项和对象由只读目录校验，预览后冻结全部字段。
function next() {
  if (!props.writable || busy.value || impact.value) return;
  held.value = false;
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
  <div class="space-y-6">
    <section class="access-block">
      <h3>{{ t('record') }}</h3>
      <DirectRecords
        :disabled="busy || issue === 'stale'"
        :panel="panel"
        :writable="writable && !impact"
        @revoke="choose"
      />
    </section>
    <section class="access-block">
      <OsNotice v-if="!writable">{{ t('self') }}</OsNotice>
      <template v-else>
        <!-- 个人允许与明确拒绝均只能选择一条核准事项、一个对象。 -->
        <fieldset
          v-if="!impact"
          class="space-y-4"
          :disabled="busy || issue === 'stale'"
        >
          <h3 ref="formTitle" tabindex="-1">
            {{ record ? $t('osAccess.access.target') : t('direct') }}
          </h3>
          <div v-if="record" class="space-y-4">
            <GrantFacts v-bind="original" />
            <DirectWarning
              :later="!!form.revokeAt"
              :panel="panel"
              :target="record"
              action="REVOKE"
            />
            <p class="access-hint">{{ t('revokeNote') }}</p>
            <label class="access-field">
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
            <label class="access-field">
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
            <label class="access-field">
              <span>{{ t('item') }}</span>
              <Select
                v-model:value="visibleItem"
                data-testid="direct-item"
                class="w-full"
                :disabled="busy || issue === 'stale'"
                :options="itemOptions"
              />
            </label>
            <label class="access-field">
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
            <Dimensions :item="item" :ids="[form.objectId]" />
            <!-- 拒绝会压过其他来源，填写时就写清。 -->
            <DirectWarning
              v-if="form.action === 'DENY'"
              :panel="panel"
              :target="blocking"
              action="DENY"
            />
            <!-- 时刻和按账套日历核验的业务日分别输入。 -->
            <label class="access-field">
              <span>{{ t('from') }} · {{ inputZone }}</span>
              <Input
                v-model:value="form.from"
                data-testid="direct-from"
                type="datetime-local"
                step="1"
              />
              <span class="access-hint">{{ t('today') }}</span>
            </label>
            <label class="access-field">
              <span>{{ t('until') }} · {{ inputZone }}</span>
              <Input
                v-model:value="form.until"
                data-testid="direct-until"
                required
                type="datetime-local"
                step="1"
              />
            </label>
            <p class="m-0">{{ t('dates') }} · {{ inputZone }}</p>
            <div class="grid gap-3 sm:grid-cols-2">
              <label class="access-field">
                <span>{{ t('dateFrom') }}</span>
                <Input
                  v-model:value="form.dateFrom"
                  data-testid="direct-date-from"
                  type="date"
                  required
              /></label>
              <label class="access-field">
                <span>{{ t('dateTo') }}</span>
                <Input
                  v-model:value="form.dateTo"
                  data-testid="direct-date-to"
                  type="date"
                  required
              /></label>
            </div>
          </template>
          <label ref="reasonLabel" class="access-field">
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
          class="access-box space-y-3"
        >
          <h3>{{ t('impact') }} · {{ t(form.action) }}</h3>
          <!-- 确认以前就说清还缺一位核准人。 -->
          <OsNotice
            v-if="impact?.pending"
            data-testid="direct-pending"
            kind="warn"
          >
            {{ $t('osAccess.hold.pending') }}
          </OsNotice>
          <!-- 新增与拒绝分列起点和申请截止：即时写确认后生效，预约写实际起点，截止不含端点。 -->
          <GrantFacts v-bind="review" />
          <OsFacts :rows="counts" />
          <DirectWarning
            v-if="record"
            :later="!!form.revokeAt"
            :panel="panel"
            :target="record"
            action="REVOKE"
          />
          <DirectWarning
            v-else-if="form.action === 'DENY'"
            :panel="panel"
            :target="blocking"
            action="DENY"
          />
        </section>
        <!-- 待核不是失败也不是已授权，单独说明。 -->
        <OsNotice
          v-if="held"
          ref="heldNotice"
          data-testid="direct-held"
          class="mt-4 scroll-mb-24"
          kind="warn"
          role="status"
        >
          {{ t('held') }}
        </OsNotice>
        <OsNotice
          v-if="issue"
          data-testid="direct-issue"
          class="mt-4 scroll-mb-24"
          kind="bad"
        >
          {{ t(issue) }}
        </OsNotice>
        <div data-testid="direct-actions" class="access-actions">
          <Button
            v-if="!impact"
            data-testid="direct-dismiss"
            :disabled="busy"
            @click="emit('cancel')"
          >
            {{ $t('osAccess.access.dismiss') }}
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
            {{ $t(confirmText) }}
          </Button>
        </div>
      </template>
    </section>
  </div>
</template>
<style scoped src="./access.css"></style>
