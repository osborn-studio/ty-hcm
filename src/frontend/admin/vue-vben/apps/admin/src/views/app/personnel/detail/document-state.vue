<script setup lang="ts">
// 按证件和工资卡分别展示清除日期或补齐入口。
import type { documentStatus } from './model';

import { $t } from '@vben/locales';

defineProps<{
  bank?: boolean; // 工资卡与证件分开处理
  complete: boolean; // 可提交对应资料申请
  state: NonNullable<ReturnType<typeof documentStatus>>; // 仅当前授权的状态
}>();
defineEmits<{ open: [] }>();
const t = (key: string) => $t(`personnelDetail.${key}`); // 状态文案
</script>

<template>
  <div class="border-border grid grid-cols-[36%_1fr] border-b border-r">
    <dt class="bg-muted text-muted-foreground px-3 py-2">
      {{ t(bank ? 'bankNumber' : 'identityNumber') }}
    </dt>
    <dd class="m-0 px-3 py-2">
      <template v-if="state.label === 'clearDate'">
        {{ $t('personnelDetail.clearDate', { day: state.day }) }}
      </template>
      <template v-else-if="state.label === 'cleared'">
        {{ t('cleared') }} · {{ state.day }}
      </template>
      <template v-else>
        {{ t(state.label) }}
        <a-button
          v-if="complete"
          type="link"
          size="small"
          @click="$emit('open')"
        >
          {{ t('complete') }}
        </a-button>
      </template>
    </dd>
  </div>
</template>
