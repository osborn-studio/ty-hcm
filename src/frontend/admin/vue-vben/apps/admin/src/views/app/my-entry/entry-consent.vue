<script setup lang="ts">
// 只读项逐项核对、真实性声明及提交前确认。
import { $t } from '@vben/locales';

import {
  Checkbox as ACheckbox,
  CheckboxGroup as ACheckboxGroup,
  Modal as AModal,
} from 'ant-design-vue';

import { entryLabel } from './shared/labels';

defineProps<{
  reasons?: Record<string, string>; // 逐项原因
  keysToCheck: string[]; // 此次需本人再次核对的内容
  disabled: boolean; // 未齐件、未声明或仍在办理
  supplement: boolean; // 退回后的按钮名称
  busy: boolean; // 防止连点
}>();
defineEmits<{ submit: []; previous: [] }>();
const checked = defineModel<string[]>('checked', { required: true }); // 已逐项核准的内容
const truth = defineModel<boolean>('truth', { required: true }); // 本单真实性声明
const open = defineModel<boolean>('open', { required: true }); // 确认窗口
</script>

<template>
  <a-card
    v-if="keysToCheck.length"
    :title="$t('myEntry.recheck')"
    :bordered="false"
  >
    <a-checkbox-group v-model:value="checked" class="flex flex-col gap-3">
      <div v-for="key in keysToCheck" :key="key">
        <a-checkbox :value="key"
          >{{ entryLabel(key) }} · {{ $t('myEntry.confirm') }}</a-checkbox
        >
        <div
          v-if="reasons?.[key]"
          class="text-muted-foreground ml-6 whitespace-pre-wrap"
        >
          {{ reasons[key] }}
        </div>
      </div>
    </a-checkbox-group>
    <slot name="dispute"></slot>
  </a-card>
  <!-- 每次提交都需要本人的独立声明。 -->
  <section class="paper">
    <a-checkbox v-model:checked="truth">{{ $t('myEntry.declare') }}</a-checkbox>
  </section>
  <footer>
    <a-button v-if="!supplement" :disabled="busy" @click="$emit('previous')">{{
      $t('myEntry.previousStep')
    }}</a-button>
    <slot name="save"></slot>
    <a-button
      type="primary"
      :disabled="disabled"
      :loading="busy"
      @click="open = true"
    >
      {{ entryLabel(supplement ? 'supplementSubmit' : 'submit') }}
    </a-button>
  </footer>
  <!-- 提交提示解释不可自行修改的后果。 -->
  <a-modal
    v-model:open="open"
    :title="$t('myEntry.submitTitle')"
    :ok-text="$t('myEntry.submitYes')"
    :confirm-loading="busy"
    :ok-button-props="{ disabled }"
    :cancel-text="$t('myEntry.cancel')"
    @ok="$emit('submit')"
  >
    {{ $t('myEntry.submitNote') }}
  </a-modal>
</template>
