<script setup lang="ts">
// 入职单上遮住的一项。办理详情、已取消的单子和送审后的核验页共用，点「查看」只按原单取这一项。
import { computed } from 'vue';

import { usePersonnel } from '#/api';
import { PersonnelMasked } from '#/views/app/personnel/shared';

import { entryReader } from './reveal';

const props = defineProps<{
  caseId?: string; // 原单定位，换单时重新遮住
  item: string; // 遮住的项目，也是查看时要填的名称
  label: string; // 资料名称，供读屏区分按钮
  tail?: string; // 后四位，工资和过短的号码没有
  unit?: string; // 遮住时仍显示的计薪单位
}>();
const { verify } = usePersonnel();
const reader = computed(() => entryReader(verify, props.caseId ?? '')); // 只按本单取
</script>

<template>
  <PersonnelMasked
    :guard="reader.guard"
    :label="label"
    :read="() => reader.read(item)"
    :subject="caseId"
    :tail="tail"
  >
    <span v-if="unit">{{ unit }}</span>
  </PersonnelMasked>
</template>
