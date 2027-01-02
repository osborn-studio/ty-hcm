<script setup lang="ts">
// 右栏的人数。没读到时说没读到，不写 0。
import type { Block } from './use-today';

import { computed } from 'vue';

import { OsCard, OsFacts, OsState } from '#/components/os';

import PlainLink from './plain-link.vue';
import { t } from './words';

const props = defineProps<{
  /** 人数这一块现在的情况。 */
  block: Block;
}>();
defineEmits<{ retry: [] }>();

// 名册数不出没有权限看的人，零分不清是没有还是看不到，所以不写 0 人。
// 在职数不到时写没有记录，待入职数不到时不列。
const rows = computed(() => {
  const { active = 0, pending = 0 } = props.block.found?.people ?? {};
  const people = [{ count: active, key: 'active' }];
  if (pending > 0) people.push({ count: pending, key: 'pending' });
  return people.map(({ count, key }) => ({
    key,
    label: t(`people.${key}`),
    value: count > 0 ? t('people.count', { n: count }) : undefined,
  }));
});
</script>
<template>
  <OsCard data-testid="today-people" :title="t('people.title')">
    <OsState
      v-if="block.phase === 'failed'"
      kind="failed"
      :title="t('block.people')"
      @retry="$emit('retry')"
    />
    <OsState v-else-if="block.phase !== 'ready'" kind="loading" />
    <template v-else>
      <OsFacts :rows="rows" />
      <PlainLink to="/app/personnel">{{ t('people.go') }}</PlainLink>
    </template>
  </OsCard>
</template>
