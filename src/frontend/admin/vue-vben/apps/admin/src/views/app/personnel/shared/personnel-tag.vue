<script setup lang="ts">
// 按字段选取进度、事项或其他枚举名称，缺少字段不占空间。
import type { PersonnelLabelGroup } from '../../../../api';

import { personnelLabel, personnelTone } from '../../../../api';

withDefaults(
  defineProps<{
    group?: PersonnelLabelGroup; // 默认办理进度
    value?: string; // 接口状态
  }>(),
  { group: 'progress', value: '' },
);
</script>

<template>
  <a-tag
    v-if="value"
    class="m-0 rounded-md"
    :color="personnelTone(group, value)"
  >
    {{ personnelLabel(group, value) }}
  </a-tag>
</template>
