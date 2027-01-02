<script setup lang="ts">
// 工作台的改期审批仅取当前单据的前后日期及编制差额。
import type { Comparison } from '#/views/app/personnel/approval/comparison';
import type { Ticket } from '#/views/app/personnel/approval/desk';

import { onMounted, ref, shallowRef } from 'vue';

import { personnelMessage, usePersonnel } from '#/api';
import { postFields } from '#/views/app/personnel/approval/comparison';
import { target } from '#/views/app/personnel/approval/desk';
import Fields from '#/views/app/personnel/approval/fields.vue';
import { PersonnelCompare, PersonnelState } from '#/views/app/personnel/shared';

import { t, unread } from '../arrival/display';
import { invalid } from '../arrival/guard';
import { changes } from './change';

const props = defineProps<{ row: Ticket; zone?: string }>();
const emit = defineEmits<{ ready: [value: boolean] }>();
const api = usePersonnel();
const detail = shallowRef<Comparison>(); // 当前待办对照
const error = ref(''); // 安全错误信息

// 重新加载时不沿用上一次的审批依据。
async function load() {
  detail.value = undefined;
  error.value = '';
  emit('ready', false);
  try {
    const reply = await api.approval.ReadPersonnelPageCompare(
      target(props.row),
    );
    if (reply.comparison?.kind !== 'ENTRY_DATE') invalid(409);
    detail.value = reply.comparison;
    emit('ready', true);
  } catch (error_) {
    error.value = personnelMessage(error_, 'failed');
  }
}
onMounted(load);
</script>

<template>
  <PersonnelState
    :state="detail ? 'ready' : error ? 'failed' : 'loading'"
    :message="unread(error)"
    @retry="load"
  >
    <template v-if="detail">
      <PersonnelCompare
        :rows="[
          { label: t('plan'), ...changes(detail) },
          { label: t('probationEnd'), ...changes(detail, 'probationEnd') },
        ]"
      />
      <p v-if="detail.reason" class="change-reason">
        <strong>{{ t('reason') }}</strong> {{ detail.reason }}
      </p>
      <Fields
        v-for="(post, index) in detail.posts"
        :key="index"
        title="headcount"
        :values="postFields(post)"
      />
    </template>
  </PersonnelState>
</template>

<style scoped>
/* 原因可能分段填写，保留换行。 */
.change-reason {
  margin: var(--os-s3) 0;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}
</style>
