<script setup lang="ts">
// 独立处置面板只展示本单可见的业务摘要。
import type { Ticket } from '../../../personnel/approval/desk';

import Fields from '../../../personnel/approval/fields.vue';

defineProps<{
  row: Ticket; // 工作台单据
  zone: string; // 公司时区
}>();
</script>

<template>
  <a-alert
    v-if="row.blockedReason"
    type="error"
    show-icon
    :message="row.blockedReason"
  />
  <Fields
    :values="{
      employeeName: row.employeeName,
      staffNo: row.staffNo,
      store: row.storeName,
      position: row.positionName,
      content: row.content,
      effectiveOn: row.effectiveOn,
    }"
  />
</template>
