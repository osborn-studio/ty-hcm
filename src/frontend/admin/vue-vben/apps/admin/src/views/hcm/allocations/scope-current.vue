<script lang="ts" setup>
// 现有授权清单，每条都写能做什么、能看谁、到什么时候。
import type { CurrentGrant } from './scope-current';

import { OsList } from '#/components/os';

import GrantFacts from '../../app/access/grant-facts.vue';

defineProps<{
  /** 已整理好的授权。 */
  grants: readonly CurrentGrant[];
  /** 清单名称，读屏和标题共用。 */
  label: string;
}>();
</script>

<template>
  <section class="scope-current" data-scope-current>
    <h3>{{ label }}</h3>
    <OsList :label="label">
      <li v-for="grant in grants" :key="grant.key">
        <GrantFacts
          :can="grant.can"
          :days="grant.days"
          :from="grant.from"
          :source="grant.source"
          :until="grant.until"
          :who="grant.who"
        />
      </li>
    </OsList>
  </section>
</template>

<style scoped>
.scope-current {
  padding: var(--os-s3) var(--os-s4);
  background: var(--os-sunken);
  border-radius: var(--os-r-md);
}

.scope-current h3 {
  margin: 0;
  font-weight: var(--os-w-bold);
}

/* 每条授权之间用细线分开。 */
.scope-current li {
  padding: var(--os-s2) 0;
}

.scope-current li + li {
  border-top: var(--os-bw) solid var(--os-line);
}
</style>
