<script setup lang="ts">
// 图46自填交接，已保存的完成记录不再开放覆盖。
import type { Choice } from '../personnel-entry/presentation';
import type { Draft, Handover } from './issue';

import { computed } from 'vue';

import { RadioGroup as ARadioGroup } from 'ant-design-vue';

import { protectedItem } from './draft';
import { t } from './presentation';

const props = defineProps<{ owners: Choice[]; saved: Draft }>(); // 责任人和保存稿
const items = defineModel<Handover[]>({ required: true }); // 当前填写
// 无姓名授权时不显示负责人列，过期的负责人也不回显编号。
const headers = computed(() =>
  props.owners.length > 0
    ? ['task', 'responsible', 'completed', 'note']
    : ['task', 'completed', 'note'],
);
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
  <a-card v-if="owners.length > 0 || items.length > 0">
    <template #title>
      {{ t('tasks') }}
      <span class="text-muted-foreground ml-2 text-sm font-normal">{{
        t('taskHint')
      }}</span>
    </template>
    <template #extra>
      <a-button v-if="owners.length > 0" type="link" @click="add">
        {{ t('add') }}
      </a-button>
    </template>
    <div class="overflow-auto">
      <table class="w-full min-w-[780px] text-left">
        <thead class="bg-muted">
          <tr>
            <th v-for="key in headers" :key="key" class="p-2">
              {{ t(key) }}
            </th>
          </tr>
        </thead>
        <!-- 原稿中的事项保持顺序，只有新添的事项可以移除。 -->
        <tbody>
          <tr
            v-for="(item, i) in items"
            :key="i"
            class="border-border border-b"
            :inert="protectedItem(saved, i)"
          >
            <td class="w-1/5 p-2">
              <a-input
                v-model:value="item.title"
                :aria-label="t('task')"
                :disabled="protectedItem(saved, i)"
              />
            </td>
            <td v-if="owners.length > 0" class="w-1/5 p-2">
              <a-select
                :value="visibleOwner(item.owner)"
                @update:value="item.owner = $event"
                class="w-full"
                :aria-label="t('responsible')"
                show-search
                option-filter-prop="label"
                :options="owners"
                :disabled="protectedItem(saved, i)"
              />
            </td>
            <td class="w-56 p-2">
              <ARadioGroup
                v-model:value="item.completed"
                :disabled="protectedItem(saved, i)"
                :options="[
                  { label: t('done'), value: true },
                  { label: t('open'), value: false },
                ]"
              />
            </td>
            <td class="p-2">
              <div class="flex">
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
    </div>
  </a-card>
</template>
