<script setup lang="ts">
// 固定节点只支持主管、实际企业角色或核准人员。角色数量不作四个限制。
import type {
  FlowTarget,
  RuleChange,
  WorkRules,
} from '#/api/composables/enterprise-workflow';

import { computed, ref } from 'vue';

import { useI18n } from '@vben/locales';

import { Button } from 'ant-design-vue';

import { OsList, OsNotice, OsRow, OsState } from '#/components/os';

import { instant, localZone } from '../access/direct';
import { zoneLabel } from '../presentation';
import { messages } from './messages';
import { timeText } from './presentation';

const props = defineProps<{ rules: WorkRules }>();
const emit = defineEmits<{ publish: [RuleChange] }>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
const say = (key: string) => t(key); // 展示函数只需要按键取词
const scope = ref(-1);
const count = ref(1);
const start = ref('');
const end = ref('');
const reason = ref('');
const invalid = ref(false);
const steps = ref([
  { mode: 'PERSON', id: '' },
  { mode: 'PERSON', id: '' },
]);
const visible = computed(() => steps.value.slice(0, count.value));
function build(v: { id: string; mode: string }): FlowTarget {
  return {
    mode: v.mode,
    roleId: v.mode === 'ROLE' ? Number(v.id) : undefined,
    personKey: v.mode === 'PERSON' ? v.id : undefined,
  };
}
function label(n: FlowTarget) {
  if (n.mode === 'MANAGER') return t('MANAGER');
  const rows = n.mode === 'PERSON' ? props.rules.people : props.rules.roles;
  return (
    rows?.find((v) => v.id === (n.personKey || String(n.roleId)))?.name ??
    t('changed')
  );
}
function name(business?: string, id?: string) {
  return (
    props.rules.scopes?.find((s) => s.business === business && s.id === id)
      ?.name ?? id
  );
}

// 输入为本机时区时间，传输带时区的绝对时刻。
function publish() {
  const obj = props.rules.scopes?.[scope.value];
  const from = instant(start.value);
  const until = instant(end.value);
  const nodes = visible.value.map((v) => build(v));
  if (
    !obj ||
    !from ||
    !until ||
    from >= until ||
    !reason.value.trim() ||
    nodes.some((v) => v.mode !== 'MANAGER' && !v.personKey && !v.roleId)
  ) {
    invalid.value = true;
    return;
  }
  const rule = {
    business: obj.business,
    objectId: obj.id,
    from,
    until,
    nodes,
    revision: undefined,
    id: undefined,
    name: undefined,
  };
  emit('publish', {
    guard: props.rules.guard,
    requestKey: crypto.randomUUID(),
    reason: reason.value.trim(),
    rule,
  });
}
</script>
<template>
  <section class="work-form" data-testid="work-config">
    <div>
      <h3>{{ t('rules') }}</h3>
      <p class="work-note">
        {{ t('reviewNote') }} {{ t('timeZone') }} ·
        {{ zoneLabel(localZone, locale ?? 'zh-CN') }}
      </p>
    </div>
    <form class="work-grid" @submit.prevent="publish">
      <label>
        <span>{{ t('target') }}</span>
        <select v-model="scope" data-testid="rule-scope">
          <option disabled :value="-1">{{ t('select') }}</option>
          <option v-for="(row, i) in rules.scopes" :key="i" :value="i">
            {{ t(row.business || 'business') }} · {{ row.name }}
          </option>
        </select>
      </label>
      <label>
        <span>{{ t('reviewers') }}</span>
        <select v-model="count" data-testid="rule-count">
          <option :value="1">{{ t('single') }}</option>
          <option :value="2">{{ t('two') }}</option>
        </select>
      </label>
      <label>
        <span>{{ t('start') }}</span>
        <input
          v-model="start"
          data-testid="rule-start"
          required
          type="datetime-local"
        />
      </label>
      <label>
        <span>{{ t('end') }}</span>
        <input
          v-model="end"
          data-testid="rule-end"
          required
          type="datetime-local"
        />
      </label>
      <!-- 每一道审批一组：先选方式，再选角色或人。 -->
      <div v-for="(step, i) in visible" :key="i" class="work-step">
        <label>
          <span>{{ t(i === count - 1 ? 'approve' : 'review') }}</span>
          <select
            v-model="step.mode"
            :data-testid="`rule-mode-${i}`"
            @change="step.id = ''"
          >
            <option
              v-for="o in ['ROLE', 'PERSON', 'MANAGER']"
              :key="o"
              :value="o"
            >
              {{ t(o) }}
            </option>
          </select>
        </label>
        <label v-if="step.mode !== 'MANAGER'">
          <span>{{ t(step.mode) }}</span>
          <select v-model="step.id" :data-testid="`rule-person-${i}`" required>
            <option disabled value="">{{ t('select') }}</option>
            <option
              v-for="p in step.mode === 'PERSON' ? rules.people : rules.roles"
              :key="p.id"
              :value="p.id"
            >
              {{ p.name }} · {{ p.id }}
            </option>
          </select>
        </label>
      </div>
      <label class="work-wide">
        <span>{{ t('ruleReason') }}</span>
        <input
          v-model="reason"
          data-testid="rule-reason"
          maxlength="500"
          required
        />
      </label>
      <OsNotice v-if="invalid" class="work-wide" kind="bad">
        {{ t('invalid') }}
      </OsNotice>
      <div class="work-wide">
        <Button data-testid="rule-publish" html-type="submit" type="primary">
          {{ t('publish') }}
        </Button>
      </div>
    </form>
    <div class="work-part">
      <h4>{{ t('published') }}</h4>
      <OsList v-if="rules.rules?.length" :label="t('published')">
        <OsRow v-for="r in rules.rules" :key="r.id" data-testid="work-rule">
          {{ t(r.business || 'business') }} ·
          {{ name(r.business, r.objectId) }} · {{ t('version') }}
          {{ r.revision }}
          <template #meta>
            <span>{{ r.nodes?.map(label).join(' → ') }}</span>
            <span>
              {{ timeText(say, r.from, locale) }} →
              {{ timeText(say, r.until, locale) }}
            </span>
          </template>
        </OsRow>
      </OsList>
      <OsState v-else kind="empty" :title="t('empty')" />
    </div>
  </section>
</template>
<style scoped>
/* 一道审批用浅底色归成一组。 */
.work-step {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
  grid-column: 1 / -1;
  gap: var(--os-s3);
  padding: var(--os-s3);
  background: var(--os-sunken);
  border-radius: var(--os-r-md);
}
</style>
