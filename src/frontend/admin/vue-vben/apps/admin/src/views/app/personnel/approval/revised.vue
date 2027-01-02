<script setup lang="ts">
// 退回后重新提交的单据，先说明这次改了哪几项。
import type { Comparison } from './comparison';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import OsNotice from '../../../../components/os/os-notice.vue';
import { revisionKeys } from './comparison';
import { listText, t } from './labels';

const props = defineProps<{ detail: Comparison }>();
const fields = computed(() =>
  listText(revisionKeys(props.detail).map((key) => t(key))),
);
</script>

<template>
  <OsNotice v-if="fields">
    {{ $t('osEntry.approval.revised', { fields }) }}
  </OsNotice>
</template>
