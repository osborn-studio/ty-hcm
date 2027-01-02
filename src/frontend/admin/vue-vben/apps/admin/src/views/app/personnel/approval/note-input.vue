<script setup lang="ts">
// 核对说明：名称一直看得见，填写后也不会消失。
import { $t } from '@vben/locales';

import { t } from './labels';

defineProps<{
  label?: string; // 不传时写核对说明
}>();
const note = defineModel<string>({ required: true }); // 本次填写的说明
</script>

<template>
  <label class="desk-note">
    <span>{{ label ?? $t('osEntry.approval.note') }}</span>
    <a-textarea
      v-model:value="note"
      :maxlength="500"
      :placeholder="t('explain')"
      :rows="3"
    />
  </label>
</template>

<style scoped>
.desk-note {
  display: flex;
  flex-direction: column;
  gap: var(--os-s1);
}

.desk-note > span {
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-medium);
}
</style>
