<script setup lang="ts">
// 图46自填交接，已保存的完成记录不再开放覆盖。
import type { Choice } from '../personnel-entry/presentation';
import type { Draft, Handover } from './issue';

import { computed, useId } from 'vue';

import { RadioGroup as ARadioGroup } from 'ant-design-vue';

import { OsCard } from '#/components/os';
import { say } from '#/views/app/workflow/tickets/text';

import { protectedItem } from './draft';
import { t } from './presentation';

const props = defineProps<{ owners: Choice[]; saved: Draft }>(); // 责任人和保存稿
const uid = useId(); // 把标签和控件连起来
const items = defineModel<Handover[]>({ required: true }); // 当前填写
// 无姓名授权时不显示负责人列，过期的负责人也不回显编号。
const headers = computed(() =>
  props.owners.length > 0
    ? ['task', 'responsible', 'completed', 'note']
    : ['task', 'completed', 'note'],
);
// 标题旁边写办完几项、还差几项，没有事项时不写。
const progress = computed(() => {
  const done = items.value.filter((item) => item.completed).length;
  const left = items.value.length - done;
  if (items.value.length === 0) return undefined;
  return left ? say('exitEdit.ready', { done, left }) : say('exitEdit.none');
});
function visibleOwner(owner?: string) {
  return props.owners.some((choice) => choice.value === owner)
    ? owner
    : undefined;
}

// 新增一项默认为未完成。
function add() {
  items.value.push({ title: '', note: '', owner: undefined, completed: false });
}
</script>
<template>
  <OsCard
    v-if="owners.length > 0 || items.length > 0"
    :count="progress"
    :title="t('tasks')"
  >
    <template #extra>
      <a-button v-if="owners.length > 0" type="link" @click="add">
        {{ t('add') }}
      </a-button>
    </template>
    <p class="tasks-hint">{{ t('taskHint') }}</p>
    <table v-if="items.length > 0" class="tasks">
      <thead>
        <tr>
          <th v-for="key in headers" :key="key" scope="col">{{ t(key) }}</th>
        </tr>
      </thead>
      <!-- 原稿中的事项保持顺序，只有新添的事项可以移除。手机上每项一块。 -->
      <tbody>
        <tr
          v-for="(item, i) in items"
          :key="i"
          :inert="protectedItem(saved, i)"
        >
          <td :data-label="t('task')">
            <a-input
              v-model:value="item.title"
              :aria-label="t('task')"
              :disabled="protectedItem(saved, i)"
            />
          </td>
          <td v-if="owners.length > 0" :data-label="t('responsible')">
            <label class="sr-only" :for="`${uid}-${i}`">
              {{ t('responsible') }}
            </label>
            <a-select
              :id="`${uid}-${i}`"
              :value="visibleOwner(item.owner)"
              @update:value="item.owner = $event"
              class="w-full"
              show-search
              option-filter-prop="label"
              :options="owners"
              :disabled="protectedItem(saved, i)"
            />
          </td>
          <td :data-label="t('completed')">
            <ARadioGroup
              v-model:value="item.completed"
              :disabled="protectedItem(saved, i)"
              :options="[
                { label: t('done'), value: true },
                { label: t('open'), value: false },
              ]"
            />
          </td>
          <td :data-label="t('note')">
            <div class="tasks-note">
              <a-input
                v-model:value="item.note"
                :aria-label="t('note')"
                :disabled="protectedItem(saved, i)"
              />
              <a-popconfirm
                v-if="i >= saved.handovers.length"
                :title="t('removeAsk')"
                @confirm="items.splice(i, 1)"
              >
                <a-button type="link" danger>{{ t('remove') }}</a-button>
              </a-popconfirm>
            </div>
          </td>
        </tr>
      </tbody>
    </table>
  </OsCard>
</template>
<style scoped>
/* 手机上一项一块，每格前面写项目名。 */
@media (width <= 760px) {
  .tasks thead {
    display: none;
  }

  .tasks,
  .tasks tbody,
  .tasks tr,
  .tasks td {
    display: block;
  }

  .tasks tr {
    padding: var(--os-s2) 0;
    border-top: var(--os-bw) solid var(--os-line);
  }

  .tasks td {
    padding: var(--os-s1) 0;
    border-top: 0;
  }

  .tasks td::before {
    display: block;
    font-size: var(--os-t-sm);
    color: var(--os-ink-2);
    content: attr(data-label);
  }
}

.tasks-hint {
  margin: 0 0 var(--os-s2);
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.tasks {
  width: 100%;
  table-layout: fixed;
  border-collapse: collapse;
}

.tasks th {
  padding: var(--os-s2);
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-medium);
  color: var(--os-ink-2);
  text-align: left;
}

.tasks td {
  padding: var(--os-s2);
  border-top: var(--os-bw) solid var(--os-line);
}

.tasks-note {
  display: flex;
  gap: var(--os-s2);
}
</style>
