<script setup lang="ts">
// 一行里的一个动作。业务办理有自己的侧栏，其余只通知上层。
import type { Resource, Row } from './model';
import type { RowAction } from './row-actions';

import { Button } from 'ant-design-vue';

import BusinessActions from './business-actions.vue';

defineProps<{
  /** 哪个动作。 */
  action: RowAction;
  /** 哪一类目录。 */
  resource: Resource;
  /** 这一行。 */
  row: Row;
  /** 按钮文字。 */
  text: string;
}>();
defineEmits<{ run: [action: RowAction]; saved: [] }>();
</script>
<template>
  <BusinessActions
    v-if="action === 'business'"
    :resource="resource"
    :row="row"
    @saved="$emit('saved')"
  />
  <!-- 动作名就是测试和样式用的标识。 -->
  <Button
    v-else
    :data-testid="action"
    size="small"
    @click="$emit('run', action)"
  >
    {{ text }}
  </Button>
</template>
