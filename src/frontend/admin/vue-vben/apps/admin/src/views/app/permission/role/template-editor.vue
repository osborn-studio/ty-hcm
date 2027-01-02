<script setup lang="ts">
// 模板编辑、可转授复制和核准恢复共用预览、确认及变更差异。
import type { TemplateAction } from './template';

import type {
  RoleTemplate,
  TemplateRule,
} from '#/api/composables/enterprise-roles';

import { computed, onBeforeUnmount, ref, toRaw, watch } from 'vue';

import { $t, useI18n } from '@vben/locales';

import { Button, Input, Select } from 'ant-design-vue';

import { enterpriseRoles } from '#/api/composables/enterprise-roles';
import { OsFacts, OsNotice } from '#/components/os';
import { localTime } from '#/views/hcm/allocations/scope-form';

import Dimensions from '../../access/dimensions.vue';
import { localZone } from '../../access/direct';
import { draftChanged } from '../../directory/drawer-layer';
import { zoneLabel } from '../../presentation';
import { messages } from './definition-messages';
import { useReview } from './review';
import RoleReview from './role-review.vue';
import RuleChanges from './rule-changes.vue';
import RuleText from './rule-text.vue';
import {
  canPublish,
  draftRules,
  findItem,
  invalidRules,
  ruleChanges,
  templateChange,
  templateReady,
} from './template';

const props = defineProps<{
  action: TemplateAction;
  source?: RoleTemplate;
  target: RoleTemplate;
}>();
const emit = defineEmits<{
  busy: [value: boolean];
  cancel: [];
  denied: [];
  dirty: [value: boolean];
  saved: [];
}>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
// 与本机时间输入使用同一时区，按当前界面语言解释。
const inputZone = computed(() =>
  zoneLabel(localZone, locale?.value ?? 'zh-CN'),
);
// 确认按钮写清保存的是什么。
const confirmKey = props.action === 'EDIT' ? 'TEMPLATE' : props.action;
const restoring = props.action === 'RESTORE';
const copying = props.action === 'COPY';
const rules = ref<TemplateRule[]>(
  draftRules(props.action, props.target, props.source),
);
const originalRules = structuredClone(toRaw(rules.value));
const reason = ref('');
const books = computed(() =>
  props.target.catalogs?.map((row) => ({
    label: t('book', { id: row.bookId }),
    value: row.bookId,
  })),
);
const { busy, clear, confirm, impact, issue, preview } = useReview({
  preview: enterpriseRoles.PreviewTemplate,
  apply: enterpriseRoles.ApplyTemplate,
  valid: templateReady,
  denied: () => emit('denied'),
  saved: () => emit('saved'),
});
const changes = computed(() =>
  ruleChanges(props.target.current, impact.value?.after),
);
// 规则与事由共用同一初值基线，父层只负责关闭保护。
watch(
  [rules, reason],
  () =>
    emit('dirty', !!reason.value || draftChanged(originalRules, rules.value)),
  { deep: true },
);
watch(busy, (value) => emit('busy', value));

// 账套切换时清空旧项目及其对象，重新绑定目录源版本。
function setBook(rule: TemplateRule, id?: string) {
  rule.bookId = id;
  rule.sourceVersion = props.target.catalogs?.find(
    (row) => row.bookId === id,
  )?.sourceVersion;
  rule.itemId = undefined;
  rule.objectIds = [];
}

// 同一账套可预选，但不为用户自动选择动作、范围或期限。
function add() {
  const rule: TemplateRule = {
    bookId: undefined,
    itemId: undefined,
    sourceVersion: undefined,
    objectIds: [],
    until: undefined,
  };
  if (books.value?.length === 1) setBook(rule, books.value[0]?.value);
  rules.value.push(rule);
}

// 各账套有独立的动作和对象字典，切勿按同名事项复用。
function items(rule: TemplateRule) {
  const catalog = props.target.catalogs?.find(
    (row) => row.bookId === rule.bookId,
  );
  return catalog?.items?.map((item) => ({
    value: item.id,
    label: item.name || item.id,
  }));
}

// 复制只展示该来源已获准转授的对象。
function objects(rule: TemplateRule) {
  const limit = props.source?.copyable?.find(
    (row) => row.bookId === rule.bookId && row.itemId === rule.itemId,
  );
  return findItem(props.target, rule)
    ?.objects?.filter(
      (row) => !copying || limit?.objectIds?.includes(row.id ?? ''),
    )
    .map((row) => ({ label: row.name || row.id, value: row.id }));
}

// 日期控件用本地时间；传输始终为 UTC，未编辑字段不改变精度。
function setUntil(rule: TemplateRule, value: string) {
  rule.until = Number.isFinite(Date.parse(value))
    ? new Date(value).toISOString()
    : undefined;
}

// 每一项的名字写进移除按钮，读屏时分得清是哪一项。
function ruleTitle(rule: TemplateRule, index: number) {
  return (
    findItem(props.target, rule)?.name ||
    $t('osAccess.role.ruleNo', { n: index + 1 })
  );
}

// 预览前检查模板来源、原因、对象与期限，恢复时保留完整核准快照。
function next() {
  if (!canPublish(props.action, props.target, true, props.source)) {
    issue.value = 'blocked';
    return;
  }
  if (!reason.value.trim()) {
    issue.value = 'errorReason';
    return;
  }
  if (
    !restoring &&
    invalidRules(props.target, rules.value, props.source?.copyable)
  ) {
    issue.value = 'errorRules';
    return;
  }
  const fields = { reason: reason.value, rules: rules.value };
  void preview(
    templateChange(props.action, props.target, fields, props.source),
  );
}
onBeforeUnmount(() => clear());
</script>
<template>
  <h2 class="role-title">
    {{ t(action === 'EDIT' ? 'TEMPLATE' : action) }} · {{ target.role?.name }}
  </h2>
  <p v-if="copying" class="mb-3">
    {{ t('source') }} · {{ source?.role?.name }}
  </p>
  <p v-if="restoring" class="mb-3">
    {{ t('restoreVersion', { n: target.defaultVersion }) }}
  </p>
  <OsNotice class="mb-4">
    {{ t(copying ? 'copyStep' : restoring ? 'restoreHint' : 'templateHint') }}
  </OsNotice>
  <template v-if="copying && !source?.copyable?.length">
    <p>{{ t('emptyCatalog') }}</p>
    <Button class="mt-4" data-testid="role-cancel" @click="emit('cancel')">
      {{ t('close') }}
    </Button>
  </template>
  <RoleReview
    v-else
    :busy="busy"
    :impact="impact"
    :issue="issue"
    :label="$t(`osAccess.role.do.${confirmKey}`)"
    @cancel="emit('cancel')"
    @preview="next"
    @back="clear()"
    @confirm="confirm()"
  >
    <!-- 核准恢复不允许改写条目。复制只允许删减现有来源。 -->
    <template v-if="restoring">
      <RuleText
        v-for="(rule, index) in rules"
        :key="index"
        :target="target"
        :rule="rule"
      />
    </template>
    <template v-else>
      <fieldset
        v-for="(rule, index) in rules"
        :key="index"
        class="access-box mb-3 space-y-3"
      >
        <legend class="sr-only">{{ ruleTitle(rule, index) }}</legend>
        <label class="access-field">
          <span>{{ $t('osAccess.role.book') }}</span>
          <Select
            data-testid="rule-book"
            :disabled="copying || busy"
            :value="rule.bookId"
            :placeholder="t('selectBook')"
            :options="books"
            @change="(value) => setBook(rule, String(value))"
          />
        </label>
        <!-- 三项按「能做什么、能看谁、到什么时候」的顺序填。 -->
        <label class="access-field">
          <span>{{ $t('osAccess.grant.can') }}</span>
          <Select
            data-testid="rule-item"
            v-model:value="rule.itemId"
            :disabled="copying || busy || !rule.bookId"
            :placeholder="t('item')"
            :options="items(rule)"
            @change="rule.objectIds = []"
          />
        </label>
        <label class="access-field">
          <span>{{ $t('osAccess.grant.who') }}</span>
          <Select
            v-model:value="rule.objectIds"
            data-testid="rule-objects"
            mode="multiple"
            class="w-full"
            :disabled="busy || !rule.itemId"
            :placeholder="t('objects')"
            :options="objects(rule)"
          />
        </label>
        <!-- 模板配置保留五维原值，供管理核对。 -->
        <Dimensions
          advanced
          :item="findItem(target, rule)"
          :ids="rule.objectIds"
        />
        <div class="flex flex-wrap items-end gap-3">
          <label class="access-field flex-1">
            <span>{{ $t('osAccess.grant.until') }} · {{ inputZone }}</span>
            <Input
              data-testid="rule-until"
              type="datetime-local"
              step="1"
              :disabled="busy"
              :value="localTime(rule.until)"
              @update:value="(value) => setUntil(rule, String(value))"
            />
          </label>
          <Button
            :aria-label="
              $t('osAccess.role.removeOne', { name: ruleTitle(rule, index) })
            "
            :disabled="busy"
            @click="rules.splice(index, 1)"
          >
            {{ t('remove') }}
          </Button>
        </div>
      </fieldset>
      <template v-if="!copying">
        <Button
          v-if="books?.length"
          block
          type="dashed"
          data-testid="rule-add"
          :disabled="busy"
          @click="add"
        >
          {{ t('addRule') }}
        </Button>
        <p v-else>{{ t('emptyCatalog') }}</p>
      </template>
    </template>
    <p v-if="rules.length === 0" class="access-hint role-gap">
      {{ t('emptyRules') }}
    </p>
    <label class="access-field mt-4">
      <span>{{ t('reason') }}</span>
      <Input.TextArea
        v-model:value="reason"
        data-testid="role-reason"
        required
        :disabled="busy"
        :maxlength="500"
        :rows="2"
      />
    </label>
    <!-- 确认使用服务器计算结果，显示受影响的原始对象和变更后对象。 -->
    <template #summary>
      <RuleChanges :changes="changes" :target="target" />
      <OsFacts :rows="[{ key: 'reason', label: t('reason'), value: reason }]" />
    </template>
  </RoleReview>
</template>
<style scoped src="../../access/access.css"></style>
<style scoped src="./role.css"></style>
