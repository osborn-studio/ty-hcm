<script setup lang="ts">
// 按字段选取进度、事项或其他枚举名称，缺少字段不占空间。
import type { PersonnelLabelGroup } from '../../../../api';

import { computed } from 'vue';

import { personnelLabel, personnelTone } from '../../../../api';
import OsStatus from '../../../../components/os/os-status.vue';

const props = withDefaults(
  defineProps<{
    group?: PersonnelLabelGroup; // 默认办理进度
    value?: string; // 接口状态
  }>(),
  { group: 'progress', value: '' },
);

// 红色只留给出错和退回，完成用对勾。其余都是说明，不占用「快到期」的棕黄色。
const kind = computed(() => {
  const tone = personnelTone(props.group, props.value);
  if (tone === 'red') return 'bad';
  return tone === 'green' ? 'good' : 'note';
});
</script>

<template>
  <OsStatus v-if="value" :kind="kind">
    {{ personnelLabel(group, value) }}
  </OsStatus>
</template>
