<script setup lang="ts">
// 终审核实两份档案，不能更改已提交的号码选择和分配结果。
import type { Comparison } from './comparison';
import type { Ticket } from './desk';
import type { Pair } from './pair';

import { computed, onMounted, ref, watch } from 'vue';

import { personnelMessage, usePersonnel } from '#/api';

import { PersonnelState } from '../shared';
import Fields from './fields.vue';
import { t } from './labels';
import { needsProof, pairReady } from './pair';

const props = defineProps<{ detail: Comparison; row: Ticket }>();
const emit = defineEmits<{ pair: [value: Pair]; ready: [value: boolean] }>();
const { roster } = usePersonnel();
const pair = ref<Pair>({ from: {}, to: {} }); // 现场核对
const error = ref('');
const loaded = ref(false);
const identity = ref<{ fromIdentity?: string; toIdentity?: string }>({});
// 拆回按原档分别恢复归属，不选合并保留方向。
const split = computed(
  () =>
    props.detail.kind === 'SPLIT' ||
    props.detail.pair?.kind === 'SPLIT' ||
    props.row.documentKind === 'SPLIT',
);
const sides = computed(() => [
  {
    key: 'from' as const,
    archive: props.detail.pair?.fromArchive,
    number: identity.value.fromIdentity,
  },
  {
    key: 'to' as const,
    archive: props.detail.pair?.toArchive,
    number: identity.value.toIdentity,
  },
]);

// 只有至少一方原件仍可核看时才请求受控身份资料。
async function readPair(caseId: string | undefined, revisionId: string) {
  const query = { caseId, revisionId };
  const data = await roster.InspectPersonnelRecordPair(query);
  const { fromUse, toUse } = data;
  const show = fromUse === 'AVAILABLE' || toUse === 'AVAILABLE';
  const read = roster.ReadPersonnelRecordIdentity;
  const view = show ? await read(query) : undefined;
  identity.value = view ?? {};
  return {
    basis: data.basis,
    items: data.items,
    fromUse,
    toUse,
    selected: props.detail.selected,
    from: {},
    to: {},
    fromReceipt: view?.fromReceipt,
    toReceipt: view?.toReceipt,
  };
}

// 对照给出显示名，独立核实接口给出提交依据。
async function load() {
  const { caseId, revisionId } = props.row;
  if (!revisionId) {
    error.value = t('conflict');
    return;
  }
  try {
    pair.value = await readPair(caseId, revisionId);
    loaded.value = true;
  } catch (error_) {
    error.value = personnelMessage(error_);
  }
}
onMounted(load);
watch(
  pair,
  (value) => {
    emit('pair', value);
    emit('ready', pairReady(value));
  },
  { deep: true },
);
</script>

<template>
  <PersonnelState
    :state="loaded ? 'ready' : error ? 'failed' : 'loading'"
    :message="error"
    @retry="load"
  >
    <section v-if="split" class="space-y-2">
      <h3 class="font-semibold">{{ t('splitTitle') }}</h3>
      <p>{{ t('splitResult') }}</p>
    </section>
    <Fields v-else title="impact" :values="{ selected: detail.selected }" />
    <section class="grid grid-cols-2 gap-4">
      <article
        v-for="side in sides"
        :key="side.key"
        class="border-border space-y-3 rounded-md border p-3"
      >
        <h3 class="font-semibold">
          {{
            t(
              split
                ? side.key === 'from'
                  ? 'splitSource'
                  : 'splitTarget'
                : side.key,
            )
          }}
        </h3>
        <Fields
          :values="{
            employeeName: side.archive?.name,
            documentNo: side.number,
          }"
        />
        <Fields
          v-for="(job, i) in side.archive?.jobs"
          :key="i"
          :values="{
            company: job.company,
            store: job.stores?.join('、'),
            staffNo: job.staffNumber,
            first: job.validFrom,
            last: job.validUntil,
          }"
        />
        <!-- 独立核实两侧，不预选经办人结论。 -->
        <div v-if="needsProof(pair)" class="flex flex-col gap-2">
          <a-checkbox
            v-for="field in [
              'register',
              'history',
              'linkProof',
              'changed',
              'changeProof',
            ] as const"
            :key="field"
            v-model:checked="pair[side.key][field]"
          >
            {{ t(field) }}
          </a-checkbox>
        </div>
        <a-checkbox
          v-if="side.number && !split"
          v-model:checked="pair[side.key].correct"
        >
          {{ t('correct') }}
        </a-checkbox>
        <a-checkbox v-model:checked="pair[side.key].verified">
          {{ t('confirmedSide') }}
        </a-checkbox>
      </article>
    </section>
    <!-- 逐公司列出保留工号，号码只在本次办理中输入。 -->
    <Fields
      v-for="(company, i) in detail.pair?.companies"
      :key="i"
      :values="{ company: company.company, staffNo: company.staffNumber }"
    />
    <section v-if="needsProof(pair)" class="flex gap-3">
      <a-select
        v-model:value="pair.documentKind"
        :placeholder="t('documentType')"
        class="w-48"
        :options="
          ['CN_ID', 'PASSPORT'].map((value) => ({ label: t(value), value }))
        "
      />
      <a-input
        v-model:value="pair.temporaryNumber"
        autocomplete="off"
        :placeholder="t('currentDocument')"
      />
    </section>
  </PersonnelState>
</template>
