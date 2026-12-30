<script setup lang="ts">
// 图 35 的整组名单核对。翻页保留本次核对结论，原件和卡号只留当前页。
import type { Ticket } from './desk';
import type { GroupChoice } from './opening';
import type { Batch, Person, ResultEvents } from './reviews';

import { computed, onMounted, reactive, ref, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { personnelMessage, personnelPaging, usePersonnel } from '#/api';

import { PersonnelState } from '../shared';
import { deskTime } from './desk';
import { t } from './labels';
import {
  batchCounts,
  listBatches,
  openingColumns,
  openingRows,
  submitGroups,
} from './opening';
import { useOutcome } from './outcome';

const props = defineProps<{ row: Ticket; zone: string }>();
const emit = defineEmits<ResultEvents>();
const { roster } = usePersonnel();
const objects = props.row.openingObjects ?? []; // 任一授权对象可读取全部获权人组
const objectId = objects.find(Boolean) ?? '';
const batches = shallowRef<Batch[]>([]); // 本页批次
const people = shallowRef<Person[]>([]); // 同一人跨公司不拆页
const batch = shallowRef<Batch>();
const choices = reactive(new Map<string, GroupChoice>()); // 不保存证件或银行卡内容
const page = ref(1);
const total = ref(0);
const loading = ref(false);
const error = ref('');
let version: string | undefined; // 当前层级的范围快照
const { busy, unknown, run } = useOutcome(emit, 'OPENING');
const rows = computed(() => openingRows(people.value));
const columns = computed(() => openingColumns(rows.value));
const summary = computed(() => batchCounts([...choices.values()], total.value));
const partial = computed(() =>
  [...choices.values()].some((value) => value.done),
);
const state = computed(() => {
  if (loading.value) return 'loading';
  if (error.value) return 'failed';
  return total.value ? 'ready' : 'empty';
});

// 翻页按批次保留快照，资料变更要求重新核对。
async function load(current = 1) {
  if (loading.value) return;
  loading.value = true;
  error.value = '';
  page.value = current;
  try {
    const data = await queryPage(current);
    total.value = data.total ?? 0;
    version = data.version;
  } catch (error_) {
    error.value = personnelMessage(error_);
  } finally {
    loading.value = false;
  }
}
onMounted(() => load());

// 批次和逐人明细的快照独立。
async function queryPage(current: number) {
  const size = personnelPaging({ page: current, pageSize: 20 }, 'size');
  const query = { ...size, version };
  if (!batch.value) {
    const data = await listBatches(roster.ListOpening, objects, query);
    batches.value = data.items ?? [];
    return data;
  }
  const batchKey = batch.value.batchKey;
  const data = await roster.DetailOpening({ ...query, objectId, batchKey });
  people.value = data.items ?? [];
  return data;
}

// 选择新批次时清除前次详情和核对记录。
function choose(value?: Batch) {
  batch.value = value;
  people.value = [];
  choices.clear();
  version = undefined;
  void load();
}

// 同一人只记录一份结论，同一份内容的重试沿用原请求号。
function mark(
  row: ReturnType<typeof openingRows>[number],
  action: string,
  note = '',
) {
  const { groupId, snapshot } = row;
  const prior = choices.get(groupId);
  if (busy.value || unknown.value || prior?.done) return;
  if (prior?.action === action && prior.note === note) return;
  choices.set(groupId, {
    action,
    groupId,
    snapshot,
    note,
    requestId: crypto.randomUUID(),
    done: false,
  });
}

// 明确提交后逐组受理，遇到不明结果绝不重放。
async function confirm() {
  if (!summary.value.ready || unknown.value) return;
  await run(() =>
    submitGroups(roster.ReviewOpening, objectId, [...choices.values()]),
  );
}

// 只能回查获权批次，消失不能证明已写入。
async function lookup() {
  try {
    await listBatches(roster.ListOpening, objects, personnelPaging({}, 'size'));
    notification.info({ message: t('unconfirmed') });
  } catch (error_) {
    const message = personnelMessage(error_);
    if (message) notification.error({ message });
  }
}
</script>

<template>
  <a-button
    v-if="batch"
    :disabled="loading || busy || unknown"
    class="self-start"
    @click="choose()"
  >
    {{ t('back') }}
  </a-button>
  <PersonnelState :state="state" :message="error" @retry="load(page)">
    <template v-if="batch">
      <div class="flex items-center gap-3">
        <strong>{{ batch.title }}</strong>
        <a-tag color="blue">{{ t('waitingCheck') }}</a-tag>
        <div class="text-muted-foreground ml-auto">
          {{ batch.submitter }} {{ deskTime(batch.submittedAt, zone) }}
          {{ $t('personnelDesk.people', { count: total }) }}
        </div>
      </div>
      <!-- 一个人多家公司时每家公司占一行，整组仅一份核对结果。 -->
      <div class="overflow-x-auto">
        <table class="w-full whitespace-nowrap text-left">
          <thead class="bg-muted">
            <tr>
              <th v-for="key in columns" :key="key" class="p-3">
                {{ t(key) }}
              </th>
              <th class="bg-muted sticky right-0 p-3">{{ t('check') }}</th>
            </tr>
          </thead>
          <tbody class="divide-border divide-y">
            <template v-for="person in rows" :key="person.groupId">
              <tr v-for="(line, index) in person.lines" :key="index">
                <td v-for="key in columns" :key="key" class="p-3">
                  {{ line[key] }}
                </td>
                <!-- 决定覆盖全部授权行，不能选择其中一家公司送核。 -->
                <td
                  v-if="index === 0"
                  :rowspan="person.lines.length"
                  class="bg-card sticky right-0 p-3"
                >
                  <a-tag v-if="person.sameName" color="orange">
                    {{ t('sameName') }}
                  </a-tag>
                  <a-tag v-if="choices.get(person.groupId)?.done" color="green">
                    {{ t('success') }}
                  </a-tag>
                  <template v-else>
                    <a-radio-group
                      :disabled="busy || unknown"
                      :value="choices.get(person.groupId)?.action"
                      :options="[
                        { label: t('correctDetails'), value: 'PASS' },
                        { label: t('hasIssue'), value: 'RETURN' },
                      ]"
                      @change="mark(person, $event.target.value)"
                    />
                    <a-textarea
                      v-if="choices.get(person.groupId)?.action === 'RETURN'"
                      :disabled="busy || unknown"
                      class="mt-2"
                      :maxlength="500"
                      :placeholder="t('returnReason')"
                      :value="choices.get(person.groupId)?.note"
                      @update:value="mark(person, 'RETURN', $event)"
                    />
                  </template>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
      <!-- 明确核对人数，并在二次确认中说明入册和退回影响。 -->
      <div class="flex flex-wrap items-center justify-end gap-3">
        <span class="text-muted-foreground mr-auto">{{
          $t('personnelDesk.summary', summary)
        }}</span>
        <template v-if="unknown">
          {{ t('unknown') }}
          <a-button @click="lookup">{{ t('lookup') }}</a-button>
        </template>
        <template v-else>
          <a-button :disabled="busy" @click="choose()">
            {{ $t('personnel.cancel') }}
          </a-button>
          <a-popconfirm
            :title="$t('personnelDesk.batchConfirm', summary)"
            :disabled="!summary.ready || busy"
            @confirm="confirm"
          >
            <a-button type="primary" :loading="busy" :disabled="!summary.ready">
              {{ $t('personnelDesk.batchSubmit', summary) }}
            </a-button>
          </a-popconfirm>
        </template>
      </div>
    </template>
    <!-- 批次级回包仅提供人数和经办信息，成员公司与门店见明细。 -->
    <a-list v-else :data-source="batches">
      <template #renderItem="{ item }">
        <a-list-item>
          {{ item.title }} · {{ item.submitter }}
          {{ deskTime(item.submittedAt, zone) }}
          {{ $t('personnelDesk.people', { count: item.people }) }}
          <a-button type="link" @click="choose(item)">{{ t('view') }}</a-button>
        </a-list-item>
      </template>
    </a-list>
    <a-pagination
      v-if="total > 20"
      :current="page"
      :page-size="20"
      :disabled="busy || unknown || partial"
      :show-size-changer="false"
      :total="total"
      @change="load"
    />
  </PersonnelState>
</template>
