<script setup lang="ts">
// 核验单只展示后端给出的摘要、工号检查结果与用工安排名称。
import type { View } from './decision';

import { computed } from 'vue';

import { Alert as AAlert } from 'ant-design-vue';

import { PersonnelHistory } from '#/views/app/personnel/shared';

import { arrangement, preflight } from './checks';
import { label, verificationTime } from './display';

const props = defineProps<{
  busy: boolean; // 禁用转交
  top?: boolean; // 顶部人员栏
  view: View; // 当前原单授权摘要
}>();
defineEmits<{
  action: [name: 'EDIT_JOB' | 'EDIT_PROXY' | 'TAKEOVER'];
  pause: [];
  reload: [];
}>();
// 已绑定原档案时继续本单，需转回原账号的专号走独立核实。
const record = computed(() => {
  const { duplicate, duplicateActions } = props.view;
  if (!duplicate || !['EXISTING', 'REHIRE'].includes(duplicate)) return;
  if (!duplicateActions?.includes(duplicate)) return 'linked';
  return duplicate === 'REHIRE' ? 'byRehire' : 'byRecord';
});
const check = computed(() => preflight(props.view));
const terms = computed(() => arrangement(props.view));
const can = (key: string) => props.view.actions?.includes(key);

// 共用的申请信息只呈现实际存在的字段。
const info = computed(() => {
  const {
    employeeName,
    mode,
    submittedAt,
    handler,
    confirmation,
    proxyReason,
  } = props.view;
  const writer = mode && label(mode === 'PROXY' ? 'proxy' : 'self');
  const values = {
    employee: employeeName,
    writer,
    submittedAt: verificationTime(submittedAt, props.view.zone),
    handler,
    proxyReview: mode === 'PROXY' ? confirmation : undefined,
    proxyReason,
  };
  return Object.entries(values).filter(([, value]) => value);
});
const history = computed(
  () =>
    props.view.records?.map((row) => ({
      at: verificationTime(row.at, props.view.zone),
      actor: row.handler,
      action: row.action,
    })) ?? [],
);
</script>
<template>
  <dl
    v-if="top && info.length > 0"
    class="bg-card m-0 flex flex-wrap gap-x-8 gap-y-2 rounded-md p-5"
  >
    <div v-for="[key, value] in info" :key="key" class="flex gap-3">
      <dt class="text-muted-foreground">{{ label(key) }}</dt>
      <dd class="m-0">{{ value }}</dd>
    </div>
  </dl>
  <template v-if="!top">
    <!-- 查重结论不附带候选原始载荷。 -->
    <AAlert
      v-if="check.match"
      show-icon
      :type="check.match.word === 'clear' ? 'success' : 'info'"
      :message="label(record === 'linked' ? 'linked' : check.match.word)"
    />
    <section
      v-if="record && record !== 'linked'"
      class="bg-card rounded-md p-4"
    >
      <p>{{ label('ownership') }}</p>
      <a-button type="primary" :disabled="busy" @click="$emit('pause')">
        {{ label(record) }}
      </a-button>
    </section>
    <div v-if="can('TAKE_OVER') || can('EDIT_PROXY')" class="flex gap-2">
      <a-button
        v-if="can('TAKE_OVER')"
        :disabled="busy"
        @click="$emit('action', 'TAKEOVER')"
      >
        {{ label('takeover') }}
      </a-button>
      <a-button
        v-if="can('EDIT_PROXY')"
        :disabled="busy"
        @click="$emit('action', 'EDIT_PROXY')"
      >
        {{ label('editProxy') }}
      </a-button>
    </div>
    <section v-if="terms.length > 0" class="bg-card rounded-md p-5">
      <header class="mb-4 flex items-center justify-between">
        <b>{{ label('arrangement') }}</b>
        <a-button
          v-if="can('EDIT_JOB')"
          type="link"
          :disabled="busy"
          @click="$emit('action', 'EDIT_JOB')"
        >
          {{ label('editJob') }}
        </a-button>
      </header>
      <dl class="m-0 grid gap-x-6 gap-y-4 md:grid-cols-3">
        <div
          v-for="row in terms"
          :key="row.key"
          class="grid grid-cols-[8rem_1fr] gap-3"
        >
          <dt class="text-right font-medium">{{ label(row.key) }}</dt>
          <dd class="m-0 break-words">{{ row.value }}</dd>
        </div>
      </dl>
    </section>
    <!-- 预检阻碍不会修改任何逐项结论。 -->
    <AAlert
      v-if="check.number"
      show-icon
      :type="check.number.ready ? 'info' : 'warning'"
      :message="label(check.number.word)"
    />
    <AAlert
      v-if="check.capacity"
      show-icon
      :type="check.capacity.count === '0' ? 'error' : 'info'"
      :message="label(check.capacity.word, check.capacity)"
    />
    <AAlert
      v-if="check.saveFirst"
      show-icon
      type="info"
      :message="label('saveFirst')"
    />
    <AAlert
      v-for="word in check.issues"
      :key="word"
      show-icon
      type="error"
      :message="label(word)"
    />
    <a-button
      v-if="check.blocked || check.match?.word === 'checkAgain'"
      :disabled="busy"
      @click="$emit('reload')"
    >
      {{ label('recheck') }}
    </a-button>
    <details v-if="history.length > 0" class="bg-card rounded-md p-4">
      <summary class="cursor-pointer">{{ label('history') }}</summary>
      <PersonnelHistory class="mt-4" :rows="history" />
    </details>
  </template>
</template>
