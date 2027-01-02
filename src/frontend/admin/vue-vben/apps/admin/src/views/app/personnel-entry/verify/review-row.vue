<script setup lang="ts">
// 待核的一项：填写、识别、比对、结论和说明。手机上排成两三行。
import type { Decision, Evidence, View } from './decision';
import type { ReviewLine } from './display';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { Radio as ARadio, RadioGroup as ARadioGroup } from 'ant-design-vue';

import OsStatus from '../../../../components/os/os-status.vue';
import { eligible, needsNote, returnEligible } from './decision';
import { advice, field, label, placeholder } from './display';

const props = defineProps<{
  busy?: boolean; // 受理期间锁住输入
  entered: string; // 填写一列的名称
  row: ReviewLine; // 本项资料和草稿
  seen: Evidence; // 原件展示回执
  view: Partial<View>; // 本次核验投影
}>();
defineEmits<{
  choose: [value: Decision['choice']];
  owner: [value: Decision['owner']];
  retry: [];
}>();
// 草稿由抽屉持有，这里只改本项。
const data = computed(() => props.row.data);
// 只有识别不可用且后端允许时才能重新识别。
const retryable = computed(
  () =>
    props.view.actions?.includes('RETRY_RECOGNITION') &&
    ['MANUAL', 'UNAVAILABLE'].includes(props.row.item.recognitionHint ?? ''),
);
const passable = computed(() =>
  eligible(props.row.item, data.value, props.seen),
);
// 需要说明的项目给出输入框，退回时必填。
const noted = computed(
  () => data.value.choice && needsNote(props.row.item, data.value, props.seen),
);
const returning = computed(() => data.value.choice === 'return');
</script>
<template>
  <tr class="review-row">
    <th scope="row" class="review-name">{{ field(row.key) }}</th>
    <td class="review-value" :data-label="entered">
      {{ row.value || $t('os.none') }}
      <div v-if="row.item.previousReason" class="review-sub">
        {{ label('previousReason') }} {{ row.item.previousReason }}
      </div>
    </td>
    <!-- 没有读数时写明没有识别。照片名称前写请对照，不和读数混淆。 -->
    <td class="review-value" :data-label="label('recognized')">
      <strong v-if="row.kind === 'bad' && row.recognized">{{
        row.recognized
      }}</strong>
      <template v-else-if="row.recognized">{{ row.recognized }}</template>
      <template v-else-if="row.lacking">{{ label('noReading') }}</template>
      <div v-if="!row.recognized" class="review-sub">
        {{ row.skip ? '' : label('manualSource') }} {{ row.source }}
      </div>
    </td>
    <td class="review-compare">
      <OsStatus :kind="row.kind">{{ row.text }}</OsStatus>
      <a-button
        v-if="retryable"
        type="link"
        class="review-retry"
        :disabled="busy"
        @click="$emit('retry')"
      >
        {{ label('retryRecognition') }}
      </a-button>
    </td>
    <!-- 持卡人以人工判断为准，过期核对以入职日为准。 -->
    <td class="review-decision">
      <ARadioGroup
        v-if="row.key === 'bank.holder'"
        :disabled="busy"
        :value="data.owner"
        @update:value="$emit('owner', $event)"
      >
        <ARadio value="self">
          {{
            label(
              row.item.recognitionHint === 'DIFFERENCE'
                ? 'ownerMisread'
                : 'ownerSelf',
            )
          }}
        </ARadio>
        <ARadio value="other">{{ label('ownerOther') }}</ARadio>
      </ARadioGroup>
      <div v-if="row.key === 'identity.expiry'" class="review-expiry">
        <span class="review-sub">
          {{ label('onDate') }} {{ view.arrangement?.date }}
        </span>
        <ARadioGroup v-model:value="data.expired" :disabled="busy">
          <ARadio :value="false">{{ label('valid') }}</ARadio>
          <ARadio :value="true">{{ label('expired') }}</ARadio>
        </ARadioGroup>
      </div>
      <ARadioGroup
        :value="data.choice"
        :disabled="busy"
        @update:value="$emit('choose', $event)"
      >
        <ARadio value="pass" :disabled="busy || !passable">
          {{ label('pass') }}
        </ARadio>
        <ARadio
          v-if="row.item.canReturn"
          value="return"
          :disabled="busy || !returnEligible(row.item, seen)"
        >
          {{ label('return') }}
        </ARadio>
      </ARadioGroup>
      <div v-if="!eligible(row.item, {}, seen)" class="review-sub">
        {{ label('photoRequired') }}
      </div>
    </td>
    <td class="review-note">
      <div v-if="advice(row.item, data)" class="review-sub">
        {{ advice(row.item, data) }}
      </div>
      <a-input
        v-if="noted"
        v-model:value="data.note"
        aria-required="true"
        :disabled="busy"
        :maxlength="500"
        :placeholder="placeholder(row.item, data)"
        :aria-label="placeholder(row.item, data)"
      />
      <div v-if="returning" class="review-sub">
        {{ $t('osEntry.verify.reasonNeeded') }}
      </div>
    </td>
  </tr>
</template>
<style scoped>
/* 手机上名称和比对一行，两侧内容一行，结论一行，要说明时再加一行。 */
.review-row {
  @media (width <= 760px) {
    display: grid;
    grid-template-areas:
      'name compare'
      'left right'
      'decision decision'
      'note note';
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    gap: var(--os-s1) var(--os-s3);
    padding: var(--os-s3) 0;
    border-bottom: var(--os-bw) solid var(--os-line);
  }
}

.review-row > * {
  padding: 10px var(--os-s3) 10px 0;
  text-align: left;
  overflow-wrap: anywhere;
  vertical-align: top;
  border-bottom: var(--os-bw) solid var(--os-line);

  @media (width <= 760px) {
    padding: 0;
    border-bottom: 0;
  }
}

.review-name {
  font-weight: var(--os-w-bold);

  @media (width <= 760px) {
    grid-area: name;
  }
}

/* 手机上两侧各占一半，18 位号码要排在一行里才好对照。 */
.review-value {
  @media (width <= 760px) {
    font-size: var(--os-t-sm);
  }
}

/* 手机上没有表头，在内容上方写出列名。 */
.review-value::before {
  @media (width <= 760px) {
    display: block;
    font-size: var(--os-t-sm);
    color: var(--os-ink-2);
    content: attr(data-label);
  }
}

.review-compare {
  @media (width <= 760px) {
    grid-area: compare;
  }
}

.review-decision {
  @media (width <= 760px) {
    grid-area: decision;
  }
}

.review-note {
  @media (width <= 760px) {
    grid-area: note;
  }
}

.review-note:empty {
  @media (width <= 760px) {
    display: none;
  }
}

/* 日期和它的两个选项在手机上排一行。 */
.review-expiry {
  @media (width <= 760px) {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--os-s2);
    align-items: center;
  }
}

.review-sub {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.review-retry {
  height: auto;
  padding: var(--os-s1) 0;

  @media (width <= 760px) {
    min-height: var(--os-ctl);
  }
}

/* 单选在手机上按整行高度点选。 */
.review-decision :deep(.ant-radio-wrapper) {
  @media (width <= 760px) {
    align-items: center;
    min-height: var(--os-ctl);
    margin-inline-end: var(--os-s4);
  }
}
</style>
