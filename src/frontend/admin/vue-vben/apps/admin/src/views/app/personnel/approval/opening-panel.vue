<script setup lang="ts">
// 图 35 的整组名单核对。翻页保留本次核对结论，原件和卡号只留当前页。
import type { Ticket } from './desk';
import type { GroupChoice } from './opening';
import type { Batch, Person, ResultEvents } from './reviews';

import { computed, onMounted, reactive, ref, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { personnelMessage, personnelPaging, usePersonnel } from '#/api';

import OsList from '../../../../components/os/os-list.vue';
import OsRow from '../../../../components/os/os-row.vue';
import OsStatus from '../../../../components/os/os-status.vue';
import { PersonnelState } from '../shared';
import ActionBar from './action-bar.vue';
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
    error.value = personnelMessage(error_, 'failed');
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
    class="desk-opening-back"
    @click="choose()"
  >
    {{ t('back') }}
  </a-button>
  <PersonnelState :state="state" :message="error" @retry="load(page)">
    <template v-if="batch">
      <div class="desk-opening-head">
        <h3>{{ batch.title }}</h3>
        <OsStatus>{{ t('waitingCheck') }}</OsStatus>
        <span class="desk-opening-from">
          {{ batch.submitter }} {{ deskTime(batch.submittedAt, zone) }}
          {{ $t('personnelDesk.people', { count: total }) }}
        </span>
      </div>
      <!-- 一个人多家公司时每家公司占一行，整组仅一份核对结果。 -->
      <div class="desk-opening-scroll">
        <table class="desk-opening">
          <thead>
            <tr>
              <th v-for="key in columns" :key="key" scope="col">
                {{ t(key) }}
              </th>
              <th class="desk-opening-check" scope="col">{{ t('check') }}</th>
            </tr>
          </thead>
          <!-- 每人一组，手机上按组分段。 -->
          <tbody v-for="person in rows" :key="person.groupId">
            <tr v-for="(line, index) in person.lines" :key="index">
              <td v-for="key in columns" :key="key" :data-label="t(key)">
                {{ line[key] }}
              </td>
              <!-- 决定覆盖全部授权行，不能选择其中一家公司送核。 -->
              <td
                v-if="index === 0"
                :rowspan="person.lines.length"
                class="desk-opening-check"
              >
                <OsStatus v-if="person.sameName">{{ t('sameName') }}</OsStatus>
                <OsStatus v-if="choices.get(person.groupId)?.done" kind="good">
                  {{ t('success') }}
                </OsStatus>
                <template v-else>
                  <a-radio-group
                    :aria-label="t('check')"
                    :disabled="busy || unknown"
                    :value="choices.get(person.groupId)?.action"
                    :options="[
                      { label: t('correctDetails'), value: 'PASS' },
                      { label: t('hasIssue'), value: 'RETURN' },
                    ]"
                    @change="mark(person, $event.target.value)"
                  />
                  <!-- 有问题必须写原因，没写时不能提交。 -->
                  <a-textarea
                    v-if="choices.get(person.groupId)?.action === 'RETURN'"
                    :aria-label="t('returnReason')"
                    :disabled="busy || unknown"
                    :maxlength="500"
                    :placeholder="t('returnReason')"
                    :value="choices.get(person.groupId)?.note"
                    @update:value="mark(person, 'RETURN', $event)"
                  />
                </template>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <!-- 明确核对人数，并在二次确认中说明入册和退回影响。 -->
      <ActionBar :hint="$t('personnelDesk.summary', summary)">
        <template v-if="unknown">
          <span role="status">{{ t('unknown') }}</span>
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
      </ActionBar>
    </template>
    <!-- 批次级回包仅提供人数和经办信息，成员公司与门店见明细。 -->
    <OsList v-else :label="$t('osEntry.approval.batches')">
      <OsRow v-for="item in batches" :key="item.batchKey">
        {{ item.title }}
        <template #meta>
          <span>{{ item.submitter }}</span>
          <span>{{ deskTime(item.submittedAt, zone) }}</span>
          <span>{{ $t('personnelDesk.people', { count: item.people }) }}</span>
        </template>
        <template #action>
          <a-button @click="choose(item)">{{ t('view') }}</a-button>
        </template>
      </OsRow>
    </OsList>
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

<style scoped>
.desk-opening-back {
  align-self: flex-start;
}

.desk-opening-head {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s1) var(--os-s3);
  align-items: center;
}

.desk-opening-head h3 {
  margin: 0;
  font-size: 16px;
  font-weight: var(--os-w-bold);
}

.desk-opening-from {
  margin-left: auto;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);

  @media (width <= 760px) {
    flex-basis: 100%;
    margin-left: 0;
  }
}

/* 列多时只在表格里横着滚，核对一列始终看得见。 */
.desk-opening-scroll {
  overflow-x: auto;

  @media (width <= 760px) {
    overflow-x: visible;
  }
}

.desk-opening {
  width: 100%;
  text-align: left;
  white-space: nowrap;
  border-spacing: 0;
  border-collapse: separate;

  @media (width <= 760px) {
    display: block;
    white-space: normal;
  }
}

/* 手机上列名写在每一格里，表头只给读屏。 */
.desk-opening thead {
  @media (width <= 760px) {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
}

.desk-opening th {
  padding: 10px var(--os-s3);
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-medium);
  color: var(--os-ink-2);
  background: var(--os-sunken);
}

.desk-opening td {
  padding: 10px var(--os-s3);
  vertical-align: top;
  border-top: var(--os-bw) solid var(--os-line);

  @media (width <= 760px) {
    padding: 0;
    overflow-wrap: anywhere;
    border-top: 0;
  }
}

/* 手机上一人一段：几项接着排，两三行写完。 */
.desk-opening tbody {
  @media (width <= 760px) {
    display: flex;
    flex-wrap: wrap;
    gap: 2px var(--os-s3);
    padding: var(--os-s3) 0;
    border-bottom: var(--os-bw) solid var(--os-line);
  }
}

.desk-opening tbody tr {
  @media (width <= 760px) {
    display: contents;
  }
}

.desk-opening td[data-label] {
  @media (width <= 760px) {
    font-size: var(--os-t-sm);
  }
}

.desk-opening td[data-label]::before {
  @media (width <= 760px) {
    margin-right: var(--os-s1);
    color: var(--os-ink-2);
    content: attr(data-label);
  }
}

.desk-opening td[data-label]:empty {
  @media (width <= 760px) {
    display: none;
  }
}

/* 每家公司的第一格是姓名，单独占一行。 */
.desk-opening td[data-label]:first-child {
  font-weight: var(--os-w-medium);

  @media (width <= 760px) {
    flex: 1 0 100%;
    font-size: var(--os-t-md);
  }
}

/* 同一个人的第二家公司，和上一家隔开一点。 */
.desk-opening tr + tr > td:first-child {
  @media (width <= 760px) {
    padding-top: var(--os-s2);
  }
}

.desk-opening td.desk-opening-check {
  background: var(--os-surface);
}

.desk-opening .desk-opening-check {
  position: sticky;
  right: 0;

  @media (width <= 760px) {
    position: static;
    flex: 1 0 100%;
    order: 1;
  }
}

.desk-opening-check :deep(.ant-radio-group) {
  display: flex;
  gap: var(--os-s3);
}

.desk-opening-check :deep(.ant-radio-wrapper) {
  @media (width <= 760px) {
    align-items: center;
    min-height: var(--os-ctl);
  }
}
</style>
