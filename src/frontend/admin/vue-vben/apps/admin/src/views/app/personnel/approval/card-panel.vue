<script setup lang="ts">
// 仅向当代核卡人展示核验所需原照和卡号，不进入审批摘要。
import type { Ticket } from './desk';
import type { Card, ResultEvents, Review } from './reviews';

import { computed, onMounted, reactive, ref, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import { personnelMessage, usePersonnel } from '#/api';

import OsCard from '../../../../components/os/os-card.vue';
import OsNotice from '../../../../components/os/os-notice.vue';
import { PersonnelCompare, PersonnelPhoto, PersonnelState } from '../shared';
import Block from './block.vue';
import Fields from './fields.vue';
import { t } from './labels';
import NoteInput from './note-input.vue';
import ReviewActions from './review-actions.vue';
import { cardChecks, cardResult, reviewTarget } from './reviews';

const props = defineProps<{ row: Ticket }>();
const emit = defineEmits<ResultEvents>();
const { roster } = usePersonnel();
const target = reviewTarget(props.row);
const card = shallowRef<Card>();
const error = ref('');
const values = shallowRef<Record<string, string | undefined>>({});
const check = reactive({ shown: false, owner: false, explanation: '' });
const status = computed(() =>
  cardChecks(card.value?.recognitionHints ?? {}, check),
);

// 读出原卡才列变化。没有读到时分不清是没有原卡还是没有权限，只列新卡。
const replaced = computed(() => {
  const { bank, bankNumber, oldBank, oldNumber } = values.value;
  if (!oldBank && !oldNumber) return [];
  return [
    { label: t('bank'), before: oldBank, after: bank },
    { label: t('bankNumber'), before: oldNumber, after: bankNumber },
  ];
});
// 已经在变化表里的卡号不再重复列。
const plain = computed(() => {
  const { bank, bankNumber } = values.value;
  return replaced.value.length > 0 ? {} : { bank, bankNumber };
});

// 待核按人重验，本次代次不能自动切到另一笔。
async function load() {
  try {
    const page = await roster.ListCardReviews({ personId: target.personId });
    card.value = page.items?.find(
      (item) =>
        item.reviewId === target.reviewId &&
        item.generation === target.generation,
    );
    if (!card.value) emit('conflict');
  } catch (error_) {
    error.value = personnelMessage(error_, 'failed');
  }
}
onMounted(load);

// 只保留获准的原卡与新卡文本，图像直接交给受控画布。
async function read() {
  check.shown = false;
  const data: {
    oldBank?: string;
    oldNumber?: string;
  } & Awaited<ReturnType<typeof roster.ReadCardPhoto>> =
    await roster.ReadCardPhoto(target);
  values.value = {
    bank: data.bank,
    bankNumber: data.number,
    oldBank: data.oldBank,
    oldNumber: data.oldNumber,
  };
  return { content: data.content, viewKey: data.viewKey };
}

// 未确认显示成功不能核准。
async function shown(viewKey: string) {
  await roster.DisplayCardPhoto({ ...target, viewKey });
  check.shown = true;
}

// 异人卡退回，识别有疑问时必须给出核对依据。
function submit({ action, reason, requestId }: Review) {
  const input = { ...target, basis: card.value?.basis, requestId };
  if (action === 'RETURN') return roster.ReturnCard({ ...input, reason });
  if (!status.value.ready)
    throw Object.assign(new Error('PER_INVALID'), { code: 400 });
  return roster.ConfirmCard({
    ...input,
    ownerConfirmed: check.owner,
    photoViewed: check.shown,
    recognition: status.value.recognition,
    explanation: reason?.trim(),
  });
}

// 回查必须指定申请和代次。
async function lookup(input: Review) {
  const { decision } = await roster.ListCardReviews(target);
  return cardResult(decision, target, input.action);
}
</script>

<template>
  <PersonnelState
    :state="card ? 'ready' : error ? 'failed' : 'loading'"
    :message="error"
    @retry="load"
  >
    <template v-if="card">
      <!-- 先看是谁、卡改成什么，再看照片和比对。 -->
      <OsCard
        :title="
          $t(
            replaced.length > 0
              ? 'osEntry.approval.cardChange'
              : 'osEntry.approval.newCard',
          )
        "
      >
        <Block layout="stack">
          <Fields
            :values="{
              employeeName: row.employeeName,
              staffNo: row.staffNo,
              ...plain,
            }"
          />
          <PersonnelCompare :rows="replaced" />
        </Block>
      </OsCard>
      <PersonnelPhoto
        inline
        :label="t('cardPhoto')"
        :read="read"
        :shown="shown"
      />
      <Fields
        title="recognition"
        :values="{
          CARD_BANK: card.recognitionHints?.CARD_BANK,
          CARD_HOLDER: card.recognitionHints?.CARD_HOLDER,
          CARD_NUMBER: card.recognitionHints?.CARD_NUMBER,
        }"
      />
      <!-- 识别提示不代替人工核实。 -->
      <Block layout="stack">
        <OsNotice>{{ t('cardHint') }}</OsNotice>
        <a-checkbox v-model:checked="check.owner">
          {{ t('ownerConfirmed') }}
        </a-checkbox>
        <NoteInput v-if="status.explain" v-model="check.explanation" />
      </Block>
      <ReviewActions
        v-if="row.actions?.includes('CHECK_CARD')"
        action="CONFIRM"
        :note="check.explanation"
        :ready="status.ready"
        :submit="submit"
        :lookup="lookup"
        @done="emit('done')"
        @locked="emit('locked', $event)"
        @conflict="emit('conflict')"
      />
    </template>
  </PersonnelState>
</template>
