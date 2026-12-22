<script setup lang="ts">
// 固定节点只支持主管、实际企业角色或核准人员。角色数量不作四个限制。
import type {
  FlowTarget,
  RuleChange,
  WorkRules,
} from '#/api/composables/enterprise-workflow';

import { computed, ref } from 'vue';

import { useI18n } from '@vben/locales';

import { instant, localZone, timeLabel } from '../access/direct';
import { zoneLabel } from '../presentation';
import { messages } from './messages';

const props = defineProps<{ rules: WorkRules }>();
const emit = defineEmits<{ publish: [RuleChange] }>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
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
  <section class="space-y-4" data-testid="work-config">
    <h3 class="font-semibold">{{ t('rules') }}</h3>
    <p class="text-muted-foreground">
      {{ t('reviewNote') }} {{ t('timeZone') }} ·
      {{ zoneLabel(localZone, locale ?? 'zh-CN') }}
    </p>
    <form class="grid gap-4 md:grid-cols-2" @submit.prevent="publish">
      <label>
        <span>
          {{ t('target') }}
        </span>
        <select v-model="scope" data-testid="rule-scope">
          <option :value="-1" disabled>{{ t('select') }}</option>
          <option v-for="(row, i) in rules.scopes" :key="i" :value="i">
            {{ t(row.business || 'business') }} · {{ row.name }}
          </option>
        </select>
      </label>
      <label>
        <span>
          {{ t('reviewers') }}
        </span>
        <select v-model="count" data-testid="rule-count">
          <option :value="1">{{ t('single') }}</option>
          <option :value="2">{{ t('two') }}</option>
        </select>
      </label>
      <label>
        <span>
          {{ t('start') }}
        </span>
        <input
          v-model="start"
          data-testid="rule-start"
          type="datetime-local"
          required
        />
      </label>
      <label>
        <span>
          {{ t('end') }}
        </span>
        <input
          v-model="end"
          data-testid="rule-end"
          type="datetime-local"
          required
        />
      </label>
      <div
        v-for="(step, i) in visible"
        :key="i"
        class="grid gap-3 rounded-lg border p-3 md:col-span-2 md:grid-cols-2"
      >
        <label>
          <span>
            {{ t(i === count - 1 ? 'approve' : 'review') }}
          </span>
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
          <span>
            {{ t(step.mode) }}
          </span>
          <select v-model="step.id" required :data-testid="`rule-person-${i}`">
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
      <label class="md:col-span-2">
        <span>
          {{ t('ruleReason') }}
        </span>
        <input
          v-model="reason"
          data-testid="rule-reason"
          required
          maxlength="500"
        />
      </label>
      <div>
        <button class="primary" data-testid="rule-publish" type="submit">
          {{ t('publish') }}
        </button>
      </div>
      <p v-if="invalid" role="alert">{{ t('invalid') }}</p>
    </form>
    <h4 class="border-t pt-3 font-semibold">{{ t('published') }}</h4>
    <p v-if="!rules.rules?.length">{{ t('empty') }}</p>
    <section
      v-for="r in rules.rules"
      :key="r.id"
      class="rounded-lg border p-3"
      data-testid="work-rule"
    >
      <strong>
        {{ t(r.business || 'business') }} · {{ name(r.business, r.objectId) }} ·
        {{ t('version') }}
        {{ r.revision }}
      </strong>
      <p>{{ r.nodes?.map(label).join(' → ') }}</p>
      <p class="text-muted-foreground text-xs">
        {{ timeLabel(r.from, locale) }} → {{ timeLabel(r.until, locale) }}
      </p>
    </section>
  </section>
</template>
