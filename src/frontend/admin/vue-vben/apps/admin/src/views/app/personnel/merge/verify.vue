<script setup lang="ts">
// 一份原件不可用时，两边都须分别核实名册和原工作。
import type { Choice, Context } from './review';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { Radio as ARadio } from 'ant-design-vue';

import { text as t } from './display';
import { needsProof } from './pair';
import { selection } from './review';

const props = defineProps<{ context: Context }>();
const choice = defineModel<Choice>({ required: true }); // 当前窗口的经办核实意见
const pair = computed(() => props.context.pair); // 原始清单
const temporary = computed(() => needsProof(pair.value)); // 需要当面核对
const documents = ['CN_ID', 'PASSPORT'].map((value) => ({
  value,
  label: $t(`personnelProfile.${value}`),
}));
// 各方仅显示本次取得的原号。
const sides = computed(() => [
  {
    key: 'from' as const,
    archive: pair.value.fromArchive,
    available: pair.value.fromUse === 'AVAILABLE',
  },
  {
    key: 'to' as const,
    archive: pair.value.toArchive,
    available: pair.value.toUse === 'AVAILABLE',
  },
]);
const checks = ['register', 'history', 'changed', 'linkProof'] as const; // 逐份核实项

// 只用本次可见原件作为选项名称。
function option(value: string) {
  if (value === 'RECORD_ONLY') return t('only');
  return value === 'FROM'
    ? props.context.identity.fromIdentity
    : props.context.identity.toIdentity;
}
</script>

<template>
  <section class="space-y-3">
    <h3>{{ t('verify') }}</h3>
    <template v-if="temporary">
      <p>{{ t('proofHint') }}</p>
      <div class="flex flex-wrap gap-2">
        <a-select
          v-model:value="choice.documentKind"
          class="min-w-36"
          :options="documents"
        />
        <a-input
          v-model:value="choice.temporaryNumber"
          :aria-label="t('temporary')"
          class="min-w-60 flex-1"
          :maxlength="64"
          autocomplete="off"
          :placeholder="t('temporary')"
        />
      </div>
    </template>
    <div class="verify-sides">
      <section v-for="side in sides" :key="side.key" class="verify-side">
        <strong>
          {{ side.archive?.name }} · {{ t('staffNo') }}
          {{ side.archive?.jobs?.[0]?.staffNumber }}
        </strong>
        <p v-if="!side.available">{{ $t('personnelProfile.missing') }}</p>
        <p v-else-if="pair.kind === 'SPLIT'">
          {{ option(side.key.toUpperCase()) }}
        </p>
        <label class="verify-line">
          <a-switch v-model:checked="choice[side.key].verified" size="small" />
          {{ t('verified') }}
        </label>
        <template v-if="temporary">
          <label v-for="check in checks" :key="check" class="verify-line">
            <a-switch v-model:checked="choice[side.key][check]" size="small" />
            {{ t(check) }}
          </label>
          <label v-if="choice[side.key].changed" class="verify-line">
            <a-switch
              v-model:checked="choice[side.key].changeProof"
              size="small"
            />
            {{ t('changeProof') }}
          </label>
        </template>
        <label
          v-if="side.available && pair.kind === 'MERGE'"
          class="verify-line"
        >
          <a-switch v-model:checked="choice[side.key].correct" size="small" />
          {{ t('valid') }}
        </label>
      </section>
    </div>
    <template v-if="pair.kind === 'MERGE'">
      <strong>{{ t('correct') }}</strong>
      <ARadio
        v-for="value in selection(context)"
        :key="value"
        :checked="choice.selected === value"
        @change="choice.selected = value"
      >
        {{ option(value) }}
      </ARadio>
      <p v-if="choice.selected === 'RECORD_ONLY'">{{ t('onlyHint') }}</p>
    </template>
  </section>
</template>

<style scoped>
/* 两份档案并排核实，手机上改成上下排。 */
.verify-sides {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--os-s4);

  @media (width <= 760px) {
    grid-template-columns: minmax(0, 1fr);
  }
}

.verify-side {
  padding: var(--os-s3);
  overflow-wrap: anywhere;
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-md);
}

/* 开关和文字一起点，手机上每行不矮于 44。 */
.verify-line {
  display: flex;
  gap: var(--os-s2);
  align-items: center;
  min-height: var(--os-ctl-s);
  cursor: pointer;
}
</style>
