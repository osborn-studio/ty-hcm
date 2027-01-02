<script setup lang="ts">
// 手机翻页：上一页、第几页、下一页。电脑上用表格自带的分页。
import { computed } from 'vue';

import { Button } from 'ant-design-vue';

import { say } from './text';

const props = defineProps<{
  current: number; // 当前页
  size: number; // 每页条数
  total: number; // 符合条件的总数
}>();
defineEmits<{ turn: [page: number] }>();

const last = computed(() => Math.max(1, Math.ceil(props.total / props.size)));
</script>
<template>
  <nav v-if="last > 1" :aria-label="say('pager.label')" class="ticket-pager">
    <Button :disabled="current <= 1" @click="$emit('turn', current - 1)">
      {{ say('pager.prev') }}
    </Button>
    <span>{{ say('pager.at', { page: current, last }) }}</span>
    <Button :disabled="current >= last" @click="$emit('turn', current + 1)">
      {{ say('pager.next') }}
    </Button>
  </nav>
</template>
<style scoped>
.ticket-pager {
  display: flex;
  gap: var(--os-s3);
  align-items: center;
  justify-content: space-between;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}
</style>
