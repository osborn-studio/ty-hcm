<script setup lang="ts">
// 退回名单只展示原提交人获准的定位信息和原因，不再次解封证件。
import type { Person, Task } from './opening';

import type { PaginationQuery } from '#/api';

import { ref, shallowRef } from 'vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  personnelFailure,
  personnelMessage,
  personnelPaging,
  usePersonnel,
} from '#/api';
import { t } from '#/views/app/personnel-entry/intake/labels';

import { personnelGrid, PersonnelState } from '../shared';
import { returnedQuery, returnedRows } from './opening';

const props = defineProps<{ batchKey?: string; objectId: string }>();
defineEmits<{ back: []; correct: []; open: [key: string] }>();
const { roster } = usePersonnel();
const failure = ref(''); // 仅显示安全消息
const version = shallowRef<string>(); // 每个列表或详情单独持有版本
const columns = props.batchKey
  ? [
      { field: 'company', title: t('company'), slots: { default: 'company' } },
      { field: 'staffNo', title: t('staffNo'), slots: { default: 'number' } },
      { field: 'returnReason', title: t('why') },
    ]
  : [
      { field: 'submittedAt', title: t('when') },
      { field: 'people', title: t('submitted') },
      { field: 'actions', title: t('view'), slots: { default: 'actions' } },
    ];
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: personnelGrid<Person | Task>(columns, load),
});

// 批次及组明细独立持有当前页码和快照。
function pageRequest(query: PaginationQuery) {
  const { page, size } = personnelPaging(query.paging, 'size');
  return returnedQuery(
    props.objectId,
    { page, size: size ?? 20 },
    version.value,
    props.batchKey,
  );
}

// 后端会按本次获权范围分页。跨页遇到名单变更从第一页重查。
async function load(query: PaginationQuery) {
  failure.value = '';
  try {
    const body = pageRequest(query);
    const result = props.batchKey
      ? await roster.DetailOpening(body)
      : await roster.ListOpening(body);
    version.value = result.version;
    return { items: result.items ?? [], total: Number(result.total ?? 0) };
  } catch (error) {
    version.value = undefined;
    failure.value =
      personnelFailure(error) === 409 ? t('conflict') : personnelMessage(error);
    return { items: [], total: 0 };
  }
}
</script>
<template>
  <div class="h-[430px]">
    <Grid :table-title="t('returnedList')">
      <template #toolbar-tools>
        <a-button @click="$emit('back')">
          {{ t(batchKey ? 'returnTable' : 'goBack') }}
        </a-button>
        <a-button v-if="batchKey" type="primary" @click="$emit('correct')">
          {{ t('resubmit') }}
        </a-button>
      </template>
      <template #actions="{ row }">
        <a-button
          v-if="row.batchKey"
          type="link"
          @click="$emit('open', row.batchKey)"
        >
          {{ t('view') }}
        </a-button>
      </template>
      <template #company="{ row }">
        <div v-for="(item, i) in returnedRows(row)" :key="i">
          {{ item.companyName }}
        </div>
      </template>
      <template #number="{ row }">
        <div v-for="(item, i) in returnedRows(row)" :key="i">
          {{ item.staffNo }}
        </div>
      </template>
      <template #empty>
        <PersonnelState
          :state="failure ? 'failed' : 'empty'"
          :empty-text="t('blank')"
          :message="failure"
          @retry="grid.reload()"
        />
      </template>
    </Grid>
  </div>
</template>
