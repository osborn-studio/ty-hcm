<script setup lang="ts">
// 原工号独立核实。证明只能在本次画布中显示。
import type { Ticket } from './desk';
import type { Old, ResultEvents, Review } from './reviews';

import { computed, onMounted, reactive, ref, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import { personnelMessage, personnelPaging, usePersonnel } from '#/api';

import OsCard from '../../../../components/os/os-card.vue';
import { PersonnelPhoto, PersonnelState } from '../shared';
import Block from './block.vue';
import Fields from './fields.vue';
import { t } from './labels';
import ReviewActions from './review-actions.vue';
import { oldDecision, oldFields } from './reviews';

const props = defineProps<{ row: Ticket }>();
const emit = defineEmits<ResultEvents>();
const { entry } = usePersonnel();
const old = shallowRef<Old>();
const error = ref('');
const note = ref('');
const viewed = ref('');
const checks = reactive({
  person: false,
  company: false,
  history: false,
  number: false,
});
const ready = computed(
  () => Boolean(viewed.value) && Object.values(checks).every(Boolean),
);
const query = {
  revisionId: props.row.resultRef,
  expectedVersion: props.row.version,
};

// 仅在本次获准的同名行中定位原案。
async function find() {
  const page = await entry.ListOldStaff({
    ...personnelPaging(),
    name: props.row.employeeName,
  });
  return page.items?.find((item) => item.revisionId === query.revisionId);
}

// 版本变化不可沿用。
async function load() {
  try {
    const row = await find();
    if (!row || row.version !== query.expectedVersion) emit('conflict');
    else old.value = row;
  } catch (error_) {
    error.value = personnelMessage(error_, 'failed');
  }
}
onMounted(load);

// 证明不进入资料状态，仅保留获权说明。
async function read() {
  const {
    content,
    extension,
    readKey,
    note: reason,
  } = await entry.ViewOldStaff(query);
  note.value = reason ?? '';
  return {
    content,
    readKey,
    mediaType: extension?.toLowerCase().endsWith('pdf')
      ? 'application/pdf'
      : undefined,
  };
}

// 取件不等同实际展示。
async function shown(readKey: string) {
  await entry.ShowOldStaff({ ...query, readKey });
  viewed.value = readKey;
}

// 原工号退补按约定不携带任何核实标记。
function submit({ action, requestId }: Review) {
  return entry.DecideOldStaff({
    ...oldDecision(props.row, action, checks, viewed.value),
    requestId,
  });
}

// 不从缺失行推测经办结果。
async function lookup(input: Review) {
  const row = await find();
  return row?.state === (input.action === 'RETURN' ? 'RETURNED' : 'PASS');
}
</script>

<template>
  <PersonnelState
    :state="old ? 'ready' : error ? 'failed' : 'loading'"
    :message="error"
    @retry="load"
  >
    <template v-if="old">
      <OsCard :title="$t('osEntry.approval.oldStaff')">
        <Fields :values="{ ...oldFields(old), explanation: note }" />
      </OsCard>
      <PersonnelPhoto
        inline
        :label="t('oldProof')"
        :read="read"
        :shown="shown"
      />
      <!-- 看过证明后逐项勾选，缺一项都不能通过。 -->
      <Block :title="$t('osEntry.approval.eachCheck')" layout="stack">
        <a-checkbox
          v-for="key in ['person', 'company', 'history', 'number'] as const"
          :key="key"
          v-model:checked="checks[key]"
        >
          {{ t(`check_${key}`) }}
        </a-checkbox>
      </Block>
      <ReviewActions
        v-if="row.actions?.includes('OLD_STAFF')"
        direct-return
        action="CONFIRM"
        :ready="ready"
        :submit="submit"
        :lookup="lookup"
        @done="emit('done')"
        @locked="emit('locked', $event)"
        @conflict="emit('conflict')"
      />
    </template>
  </PersonnelState>
</template>
