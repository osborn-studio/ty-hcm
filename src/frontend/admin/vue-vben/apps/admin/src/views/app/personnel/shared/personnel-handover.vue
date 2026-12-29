<script setup lang="ts">
// 只渲染获权事项，完成、更正等操作交由业务页按回包提供。
import { computed } from 'vue';

import { $t } from '@vben/locales';

import { personnelLabel } from '../../../../api';

interface Item {
  title?: string; // 自填事项
  kind?: string; // 固定类别
  owner?: string; // 负责人
  state?: string; // 当前核实状态
  note?: string; // 说明
}
const props = defineProps<{ rows: Item[] }>();
// 可见列只随授权投影变化重算。
const hasOwner = computed(() =>
  props.rows.some((item) => item.owner !== undefined),
);
const hasNote = computed(() =>
  props.rows.some((item) => item.note !== undefined),
);
</script>

<template>
  <section v-if="rows.length > 0">
    <h3 class="mb-3 font-semibold">{{ $t('personnel.handover') }}</h3>
    <table class="w-full table-fixed break-words text-left">
      <thead class="bg-muted">
        <tr>
          <th class="p-2">{{ $t('personnel.item') }}</th>
          <th v-if="hasOwner" class="p-2">{{ $t('personnel.owner') }}</th>
          <th class="p-2">{{ $t('personnel.done') }}</th>
          <th v-if="hasNote" class="p-2">{{ $t('personnel.note') }}</th>
          <th v-if="$slots.actions" class="p-2">
            {{ $t('personnel.actions') }}
          </th>
        </tr>
      </thead>
      <!-- 不依据单据审批状态代填交接结果。 -->
      <tbody class="divide-border divide-y">
        <tr v-for="(row, i) in rows" :key="i">
          <td class="p-2">
            {{ row.title || personnelLabel('item', row.kind ?? '') }}
          </td>
          <td v-if="hasOwner" class="p-2">{{ row.owner }}</td>
          <td class="p-2">
            {{ personnelLabel('handover', row.state || 'UNKNOWN') }}
          </td>
          <td v-if="hasNote" class="p-2">{{ row.note }}</td>
          <td v-if="$slots.actions" class="p-2">
            <slot name="actions" :row="row" :index="i"></slot>
          </td>
        </tr>
      </tbody>
    </table>
  </section>
</template>
