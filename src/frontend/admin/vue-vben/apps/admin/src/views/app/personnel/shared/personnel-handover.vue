<script setup lang="ts">
// 只渲染获权事项，完成、更正等操作交由业务页按回包提供。
import { computed } from 'vue';

import { $t } from '@vben/locales';

import { personnelLabel } from '../../../../api';
import PersonnelTag from './personnel-tag.vue';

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
    <h3 class="personnel-handover-title">{{ $t('personnel.handover') }}</h3>
    <table class="personnel-handover">
      <thead>
        <tr>
          <th scope="col">{{ $t('personnel.item') }}</th>
          <th v-if="hasOwner" scope="col">{{ $t('personnel.owner') }}</th>
          <th scope="col">{{ $t('personnel.done') }}</th>
          <th v-if="hasNote" scope="col">{{ $t('personnel.note') }}</th>
          <th v-if="$slots.actions" scope="col">
            {{ $t('personnel.actions') }}
          </th>
        </tr>
      </thead>
      <!-- 不依据单据审批状态代填交接结果。 -->
      <tbody>
        <tr v-for="(row, i) in rows" :key="i">
          <td class="personnel-handover-name">
            {{ row.title || personnelLabel('item', row.kind ?? '') }}
          </td>
          <td v-if="hasOwner">{{ row.owner }}</td>
          <td>
            <PersonnelTag group="handover" :value="row.state || 'UNKNOWN'" />
          </td>
          <td v-if="hasNote">{{ row.note }}</td>
          <td v-if="$slots.actions">
            <slot name="actions" :row="row" :index="i"></slot>
          </td>
        </tr>
      </tbody>
    </table>
  </section>
</template>

<style scoped>
.personnel-handover-title {
  margin: 0 0 var(--os-s2);
  font-size: 16px;
  font-weight: var(--os-w-bold);
}

.personnel-handover {
  width: 100%;
  table-layout: fixed;
  border-spacing: 0;
  border-collapse: collapse;
}

/* 手机上一项占两三行：事项一行，负责人、结果和说明接着排。 */
.personnel-handover,
.personnel-handover tbody {
  @media (width <= 760px) {
    display: block;
  }
}

/* 列名只给读屏。 */
.personnel-handover thead {
  @media (width <= 760px) {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
}

.personnel-handover tr {
  @media (width <= 760px) {
    display: flex;
    flex-wrap: wrap;
    gap: 2px var(--os-s3);
    align-items: center;
    padding: var(--os-s2) 0;
    border-bottom: var(--os-bw) solid var(--os-line);
  }
}

.personnel-handover th,
.personnel-handover td {
  padding: 10px var(--os-s2) 10px 0;
  text-align: left;
  overflow-wrap: anywhere;
  vertical-align: top;
  border-bottom: var(--os-bw) solid var(--os-line);

  @media (width <= 760px) {
    padding: 0;
    border-bottom: 0;
  }
}

.personnel-handover td:empty {
  @media (width <= 760px) {
    display: none;
  }
}

.personnel-handover th {
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-medium);
  color: var(--os-ink-2);
}

.personnel-handover .personnel-handover-name {
  font-weight: var(--os-w-medium);

  @media (width <= 760px) {
    flex: 1 0 100%;
  }
}
</style>
