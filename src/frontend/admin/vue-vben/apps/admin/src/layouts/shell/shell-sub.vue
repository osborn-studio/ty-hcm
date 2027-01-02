<script setup lang="ts">
// 同一入口下几页之间的切换，例如入职、异动、离职。
import type { ShellPage } from './nav';

import { pageName } from './use-shell';

defineProps<{
  /** 这一组的名字，读屏用。 */
  label: string;
  /** 可以切换的页面。 */
  pages: ShellPage[];
  /** 当前页地址。 */
  path: string;
}>();
</script>
<template>
  <nav :aria-label="label" class="shell-sub" data-testid="sub-nav">
    <RouterLink
      v-for="page in pages"
      :key="page.path"
      :aria-current="page.path === path ? 'page' : undefined"
      :to="page.path"
    >
      {{ pageName(page) }}
    </RouterLink>
  </nav>
</template>
<style scoped>
.shell-sub {
  display: flex;
  gap: var(--os-s1);
  padding: 0 calc(var(--os-s6) - var(--os-s3));
  background: var(--os-surface);
  border-bottom: var(--os-bw) solid var(--os-line);

  @media (width <= 1180px) {
    padding: 0 var(--os-s1);
  }
}

.shell-sub a {
  display: flex;
  align-items: center;
  min-height: var(--os-ctl);
  padding: 2px var(--os-s3) 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
  border-bottom: 2px solid transparent;

  &:hover {
    color: var(--os-ink);
    background: var(--os-hover);
  }

  &:focus-visible {
    outline-offset: -4px;
  }

  &[aria-current] {
    font-weight: var(--os-w-bold);
    color: var(--os-action);
    border-color: var(--os-action);
  }
}
</style>
