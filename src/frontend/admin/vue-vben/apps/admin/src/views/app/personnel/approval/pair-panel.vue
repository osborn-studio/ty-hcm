<script setup lang="ts">
// 终审核实两份档案，不能更改已提交的号码选择和分配结果。
import type { Comparison } from './comparison';
import type { Ticket } from './desk';
import type { Pair } from './pair';

import { computed, onMounted, ref, watch } from 'vue';

import { $t } from '@vben/locales';

import { personnelMessage, usePersonnel } from '#/api';

import OsCard from '../../../../components/os/os-card.vue';
import { PersonnelState } from '../shared';
import Block from './block.vue';
import Fields from './fields.vue';
import { listText, t } from './labels';
import { needsProof, pairReady, splitCard } from './pair';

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
    title: t(split.value ? 'splitSource' : 'from'),
    archive: props.detail.pair?.fromArchive,
    card: splitCard(pair.value, props.detail.pair?.fromNumber),
    number: identity.value.fromIdentity,
  },
  {
    key: 'to' as const,
    title: t(split.value ? 'splitTarget' : 'to'),
    archive: props.detail.pair?.toArchive,
    card: splitCard(pair.value, props.detail.pair?.toNumber),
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
    error.value = personnelMessage(error_, 'failed');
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
    <!-- 先说同意后的结果和保留的工号，再逐份核实。 -->
    <Block v-if="split" :title="t('splitTitle')" layout="stack">
      <p>{{ t('splitResult') }}</p>
      <!-- 换过工资卡才提醒核对，只写用哪张，不写卡号。 -->
      <p v-if="sides.some((side) => side.card)">{{ t('splitCardCheck') }}</p>
    </Block>
    <Fields v-else title="impact" :values="{ selected: detail.selected }" />
    <Block
      v-if="detail.pair?.companies?.length"
      :title="$t('osEntry.approval.keptNumbers')"
      layout="lines"
    >
      <Fields
        v-for="(company, i) in detail.pair.companies"
        :key="i"
        :values="{ company: company.company, staffNo: company.staffNumber }"
      />
    </Block>
    <Block layout="grid">
      <OsCard v-for="side in sides" :key="side.key" :title="side.title">
        <Block layout="lines">
          <Fields
            :values="{
              employeeName: side.archive?.name,
              documentNo: side.number,
              splitCard: side.card && t(`splitCard${side.card}`),
            }"
          />
          <!-- 同一份档案在几家公司任职时分段列出。 -->
          <Fields
            v-for="(job, i) in side.archive?.jobs"
            :key="i"
            :values="{
              company: job.company,
              store: listText(job.stores ?? []),
              staffNo: job.staffNumber,
              first: job.validFrom,
              last: job.validUntil,
            }"
          />
          <!-- 独立核实两侧，不预选经办人结论。 -->
          <Block layout="stack">
            <template v-if="needsProof(pair)">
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
            </template>
            <a-checkbox
              v-if="side.number && !split"
              v-model:checked="pair[side.key].correct"
            >
              {{ t('correct') }}
            </a-checkbox>
            <a-checkbox v-model:checked="pair[side.key].verified">
              {{ t('confirmedSide') }}
            </a-checkbox>
          </Block>
        </Block>
      </OsCard>
    </Block>
    <!-- 号码只在本次办理中输入，不保存。 -->
    <Block
      v-if="needsProof(pair)"
      :title="$t('osEntry.approval.document')"
      layout="grid"
    >
      <a-select
        v-model:value="pair.documentKind"
        :aria-label="t('documentType')"
        :placeholder="t('documentType')"
        :options="
          ['CN_ID', 'PASSPORT'].map((value) => ({ label: t(value), value }))
        "
      />
      <a-input
        v-model:value="pair.temporaryNumber"
        :aria-label="t('currentDocument')"
        autocomplete="off"
        :placeholder="t('currentDocument')"
      />
    </Block>
  </PersonnelState>
</template>
