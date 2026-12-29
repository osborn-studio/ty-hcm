<script setup lang="ts">
// 详情只读取经办用途的安排与办理记录，不读取证件和核验原件。
import type { Detail } from './issue';
import type { EntryRow } from './list';

import { computed, onMounted, ref, shallowRef } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { personnelMessage, usePersonnel } from '#/api';
import {
  PersonnelHistory,
  PersonnelState,
  PersonnelTag,
} from '#/views/app/personnel/shared';

import { unitText } from './issue-schema';
import { returnNotes } from './list';
import { label } from './presentation';
import { verificationTime } from './verify/display';

const props = defineProps<{ row: EntryRow }>(); // 只用原单定位
const emit = defineEmits<{ close: [] }>();
const api = usePersonnel();
const result = shallowRef<Partial<Detail>>({}); // 详情
const failure = ref(''); // 读取错误
const state = ref<'failed' | 'loading' | 'ready'>('loading');
const [Drawer, drawer] = useVbenDrawer({
  onOpenChange(open) {
    if (!open) emit('close');
  },
});
const notes = computed(() => returnNotes(result.value.reasons)); // 仅当前可见的退回说明
const records = computed(
  () =>
    result.value.records?.map((record) => ({
      // 经办详情和核验页使用同一份公司时区与分钟格式。
      at: verificationTime(record.at, result.value.zone),
      actor: record.handler,
      action: record.action,
    })) ?? [],
);
// 只读取办理时获准展示的名称。
function arrangementNames(names: Record<string, string>) {
  const named = [
    'company',
    'store',
    'position',
    'department',
    'worksite',
    'supervisor',
    'relation',
    'payGroup',
  ];
  const titles: Record<string, string> = {
    position: 'post',
    relation: 'employment',
  };
  const fields = named.map((key) => [titles[key] ?? key, names[key]]);

  return fields;
}

// 只对获权且设有名称的项生成标题。
const rows = computed(() => {
  const names = result.value.names ?? {};
  const terms = result.value.arrangement ?? {};
  const fields = arrangementNames(names);
  fields.push(
    ['start', terms.date],
    ['probationEnd', terms.probationEnd],
    ['exemptReason', terms.exemptReason],
  );
  if (terms.salary)
    fields.push(['amount', `${terms.salary} ${unitText(terms)}`]);
  if (terms.seat || terms.balance)
    fields.push([
      'seat',
      label((terms.seat ?? terms.balance) === 'COUNT' ? 'yes' : 'no'),
    ]);
  return fields.flatMap(([key, value]) =>
    key && value ? [{ name: label(key), value }] : [],
  );
});

// 原单状态变化后仍须重新按权读取。
async function read() {
  state.value = 'loading';
  try {
    result.value = await api.verify.ReadEntryVerification({
      caseId: props.row.caseId,
      purpose: 'DETAIL',
    });
    state.value = 'ready';
  } catch (error) {
    failure.value = personnelMessage(error);
    state.value = 'failed';
  }
}
onMounted(() => {
  drawer.open();
  void read();
});
</script>

<template>
  <Drawer
    :title="label('caseDetail')"
    class="w-full max-w-[780px]"
    :footer="false"
  >
    <PersonnelState :state="state" :message="failure" @retry="read">
      <div class="mb-5 flex items-center gap-3">
        <strong>{{ row.employeeName }}</strong>
        <PersonnelTag :value="result.progress || row.progress" />
        <span>{{ row.situation }}</span>
      </div>
      <section v-if="rows.length > 0" class="mb-6">
        <h3 class="mb-3 font-semibold">{{ label('terms') }}</h3>
        <dl class="grid gap-3 md:grid-cols-2">
          <div v-for="item in rows" :key="item.name">
            <dt class="text-muted-foreground">{{ item.name }}</dt>
            <dd>{{ item.value }}</dd>
          </div>
        </dl>
      </section>
      <section v-if="notes.length > 0" class="mb-6">
        <h3 class="mb-3 font-semibold">{{ label('returnNotes') }}</h3>
        <p v-for="note in notes" :key="note">{{ note }}</p>
      </section>
      <PersonnelHistory v-if="records.length > 0" :rows="records" />
    </PersonnelState>
  </Drawer>
</template>
