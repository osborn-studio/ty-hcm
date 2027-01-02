<script setup lang="ts">
// 只读项逐项核对、真实性声明及提交前确认。
import { $t } from '@vben/locales';

import {
  Checkbox as ACheckbox,
  CheckboxGroup as ACheckboxGroup,
  Modal as AModal,
} from 'ant-design-vue';

import { OsCard } from '#/components/os';

import EntryBar from './entry-bar.vue';
import { entryLabel } from './shared/labels';

defineProps<{
  busy: boolean; // 防止连点
  disabled: boolean; // 未齐件、未声明或仍在办理
  hint?: string; // 还不能提交的原因
  keysToCheck: string[]; // 此次需本人再次核对的内容
  reasons?: Record<string, string>; // 逐项原因
  supplement: boolean; // 退回后的按钮名称
}>();
defineEmits<{ previous: []; submit: [] }>();
const checked = defineModel<string[]>('checked', { required: true }); // 已逐项核准的内容
const truth = defineModel<boolean>('truth', { required: true }); // 本单真实性声明
const open = defineModel<boolean>('open', { required: true }); // 确认窗口
</script>

<template>
  <OsCard v-if="keysToCheck.length > 0" :title="$t('myEntry.recheck')">
    <ACheckboxGroup v-model:value="checked" class="entry-consent-list">
      <div v-for="key in keysToCheck" :key="key">
        <ACheckbox class="entry-consent-box" :value="key">
          {{ entryLabel(key) }} · {{ $t('myEntry.confirm') }}
        </ACheckbox>
        <div v-if="reasons?.[key]" class="entry-consent-reason">
          {{ reasons[key] }}
        </div>
      </div>
    </ACheckboxGroup>
    <slot name="dispute"></slot>
  </OsCard>
  <!-- 每次提交都需要本人的独立声明。 -->
  <section class="entry-consent-truth">
    <ACheckbox v-model:checked="truth" class="entry-consent-box">
      {{ $t('myEntry.declare') }}
    </ACheckbox>
  </section>
  <EntryBar>
    <template v-if="hint" #note>{{ hint }}</template>
    <a-button v-if="!supplement" :disabled="busy" @click="$emit('previous')">
      {{ $t('myEntry.previousStep') }}
    </a-button>
    <slot name="save"></slot>
    <a-button
      type="primary"
      :disabled="disabled"
      :loading="busy"
      @click="open = true"
    >
      {{ entryLabel(supplement ? 'supplementSubmit' : 'submit') }}
    </a-button>
  </EntryBar>
  <!-- 提交提示解释不可自行修改的后果。 -->
  <AModal
    v-model:open="open"
    :title="$t('myEntry.submitTitle')"
    :ok-text="$t('myEntry.submitYes')"
    :confirm-loading="busy"
    :ok-button-props="{ disabled }"
    :cancel-text="$t('myEntry.cancel')"
    @ok="$emit('submit')"
  >
    {{ $t('myEntry.submitNote') }}
  </AModal>
</template>

<style scoped>
/* 每项一行，退回原因跟在下面。 */
.entry-consent-list {
  display: flex;
  flex-direction: column;
  gap: var(--os-s2);
}

/* 整条文字都能点，手机上也好按。 */
.entry-consent-box {
  display: flex;
  align-items: center;
  min-height: 44px;
}

.entry-consent-reason {
  margin-left: 24px;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
  white-space: pre-wrap;
}

.entry-consent-truth {
  padding: var(--os-s2) var(--os-s4);
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);
}
</style>
