<script setup lang="ts">
// 在职名单按上传批次分页，再逐人核对全部获准的公司行。
import type { Ticket } from './desk';
import type { Batch, Person, ResultEvents, Review } from './reviews';

import { computed, onMounted, ref, shallowRef } from 'vue';

import { personnelMessage, personnelPaging, usePersonnel } from '#/api';

import { PersonnelState } from '../shared';
import { deskTime } from './desk';
import Fields from './fields.vue';
import { t } from './labels';
import ReviewActions from './review-actions.vue';
import { openingDecision, openingFields } from './reviews';

const props = defineProps<{ row: Ticket; zone: string }>();
const emit = defineEmits<ResultEvents>();
const { roster } = usePersonnel();
const batches = shallowRef<Batch[]>([]);
const people = shallowRef<Person[]>([]);
const person = shallowRef<Person>();
const batch = shallowRef<Batch>();
const page = ref(1);
const total = ref(0);
const busy = ref(false);
const error = ref('');
const agreed = ref(false);
const objectId = props.row.objectId ?? '';
let version: string | undefined; // 各级第一页生成独立快照
const state = computed(() => {
  if (busy.value) return 'loading';
  if (error.value) return 'failed';
  return total.value ? 'ready' : 'empty';
});

// 首次查询和切换层级不沿用其他快照。
async function load(current = 1) {
  busy.value = true;
  error.value = '';
  page.value = current;
  const query = {
    objectId,
    ...personnelPaging({ page: current, pageSize: 20 }, 'size'),
    version: current > 1 ? version : undefined,
  };
  try {
    const data = await queryPage(query);
    total.value = data.total ?? 0;
    version = data.version;
  } catch (error_) {
    error.value = personnelMessage(error_);
  } finally {
    busy.value = false;
  }
}
onMounted(() => load());

// 退回件不能混用核对投影。
async function queryPage(query: Parameters<typeof roster.ListOpening>[0]) {
  if (!batch.value) {
    const data = await roster.ListOpening(query);
    batches.value = data.items ?? [];
    return data;
  }
  const data = await roster.DetailOpening({
    ...query,
    batchKey: batch.value.batchKey,
  });
  people.value = data.items ?? [];
  return data;
}

// 选择新批次时清理上一份资料。
function choose(value?: Batch) {
  batch.value = value;
  person.value = undefined;
  people.value = [];
  void load();
}

// 同一人的多家公司同意或整组退回。
function submit({ action, reason, requestId }: Review) {
  const data = openingDecision(objectId, person.value ?? {}, action, reason);
  return roster.ReviewOpening({ ...data, requestId });
}

// 现行接口仅能刷新待核状态，消失不能当作成功回执。
async function lookup() {
  await roster.ListOpening({ objectId, ...personnelPaging({}, 'size') });
  return false;
}
</script>

<template>
  <a-button
    v-if="batch || person"
    class="self-start"
    @click="person ? (person = undefined) : choose()"
  >
    {{ t('back') }}
  </a-button>
  <PersonnelState :state="state" :message="error" @retry="load()">
    <template v-if="person">
      <a-alert
        v-if="person.sameName"
        type="warning"
        :message="t('sameNameHint')"
      />
      <Fields
        v-for="(item, i) in person.rows"
        :key="i"
        :values="openingFields(item.fields)"
      />
      <a-checkbox v-model:checked="agreed">{{ t('allChecked') }}</a-checkbox>
      <ReviewActions
        :key="person.groupId"
        action="PASS"
        :ready="agreed"
        :submit="submit"
        :lookup="lookup"
        @done="emit('done')"
        @conflict="emit('conflict')"
        @locked="emit('locked', $event)"
      />
    </template>
    <template v-else>
      <!-- 列表只显示本人可见的人组，卡号留在逐人核对内。 -->
      <a-list v-if="batch" :data-source="people">
        <template #renderItem="{ item }">
          <a-list-item>
            {{ item.rows?.[0]?.fields?.name }}
            {{ item.rows?.[0]?.fields?.staffNo }}
            <a-button
              type="link"
              @click="
                agreed = false;
                person = item;
              "
            >
              {{ t('process') }}
            </a-button>
          </a-list-item>
        </template>
      </a-list>
      <a-list v-else :data-source="batches">
        <template #renderItem="{ item }">
          <a-list-item>
            {{ item.title }} · {{ item.submitter }}
            {{ deskTime(item.submittedAt, zone) }}
            <a-button type="link" @click="choose(item)">
              {{ t('view') }}
            </a-button>
          </a-list-item>
        </template>
      </a-list>
      <a-pagination
        v-if="total > 20"
        :current="page"
        :page-size="20"
        :show-size-changer="false"
        :total="total"
        @change="load"
      />
    </template>
  </PersonnelState>
</template>
