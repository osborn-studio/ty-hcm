<script setup lang="ts">
// 图47已离职仍能更新未完成事项，更正前后的两条都保留。
import type { Item, Task } from './followup';
import type { Row } from './list';

import { computed, onMounted, ref, shallowRef } from 'vue';

import { personnelLabel, personnelMessage, usePersonnel } from '#/api';
import { OsStatus } from '#/components/os';
import {
  PersonnelHandover,
  PersonnelState,
} from '#/views/app/personnel/shared';
import { say } from '#/views/app/workflow/tickets/text';

import { checklist, entries, followupActions } from './followup';
import FollowupDialog from './followup-dialog.vue';
import { t } from './presentation';
import { handoverSummary } from './progress';

interface Note {
  followupId?: string; // 原事项
  proof?: string; // 补记内容
}
const props = defineProps<{ row: Row }>(); // 当前离职
const emit = defineEmits<{ refresh: [] }>(); // 主列表同步
const api = usePersonnel();
const items = shallowRef<Item[]>([]);
const notes = shallowRef<Note[]>([]);
const task = shallowRef<Task>();
const loading = ref(false);
const error = ref('');

// 将能明确定位的补记显示在对应事项下，不跨项拼接。
const rows = computed(() =>
  entries(items.value).map((entry, index) => {
    const item = items.value[index]!;
    const extra = notes.value
      .filter((n) => n.followupId && n.followupId === item.id)
      .map((n) => n.proof);
    const description = [entry.note, ...extra].filter(Boolean).join(' · ');
    return { ...entry, note: description || undefined };
  }),
);

// 先说办了几项、还差什么、谁负责，再列完整清单。
const summary = computed(() => handoverSummary(rows.value, items.value));
function pending(row: (typeof rows.value)[number]) {
  const name = row.title || personnelLabel('item', row.kind ?? '');
  const owner = row.owner
    ? say('exitEdit.owner', { name: row.owner })
    : say('exitEdit.noOwner');
  return `${name} · ${owner}`;
}

// 刷新以最新返回为准，不根据提交动作改写完成情况。
async function read() {
  loading.value = true;
  error.value = '';
  items.value = [];
  notes.value = [];
  try {
    const reply = await api.exit.ReadPersonnelFollowups({
      caseId: props.row.caseId,
    });
    items.value = checklist(reply);
    notes.value = reply.notes ?? [];
  } catch (error_) {
    error.value = personnelMessage(error_);
  } finally {
    loading.value = false;
  }
}

// 各个操作只绑定当前行的原版。
function open(index: number, action: string) {
  const item = items.value[index];
  if (item && props.row.caseId)
    task.value = { item, action, caseId: props.row.caseId };
}

// 交接写入后分别刷新详情和列表摘要。
function done() {
  task.value = undefined;
  emit('refresh');
  void read();
}
onMounted(read);
</script>
<template>
  <PersonnelState
    :state="loading ? 'loading' : error ? 'failed' : 'ready'"
    :message="error"
    @retry="read"
  >
    <div v-if="rows.length > 0" class="followup-sum">
      <OsStatus v-if="summary.left.length === 0" kind="good">
        {{ say('exitEdit.none') }}
      </OsStatus>
      <template v-else>
        <strong>
          {{
            say('exitEdit.ready', {
              done: summary.done,
              left: summary.left.length,
            })
          }}
        </strong>
        <ul>
          <li v-for="(item, i) in summary.left" :key="i">
            {{ pending(item) }}
          </li>
        </ul>
      </template>
    </div>
    <PersonnelHandover v-if="rows.length > 0" :rows="rows">
      <template #actions="{ index }">
        <OsStatus v-if="items[index]?.superseded">{{ t('prior') }}</OsStatus>
        <OsStatus v-if="items[index]?.priorId">{{ t('correction') }}</OsStatus>
        <a-button
          v-for="action in followupActions(items[index] ?? {})"
          :key="action"
          type="link"
          size="small"
          @click="open(index, action)"
        >
          {{ t(action) }}
        </a-button>
      </template>
    </PersonnelHandover>
    <p v-else>{{ t('noResult') }}</p>
    <FollowupDialog
      v-if="task"
      :task="task"
      :name="row.employeeName"
      @close="task = undefined"
      @done="done"
    />
  </PersonnelState>
</template>
<style scoped>
.followup-sum {
  padding: var(--os-s3) var(--os-s4);
  margin-bottom: var(--os-s4);
  background: var(--os-sunken);
  border-radius: var(--os-r-md);
}

.followup-sum ul {
  padding-left: 20px;
  margin: var(--os-s1) 0 0;
  list-style: disc;
}
</style>
