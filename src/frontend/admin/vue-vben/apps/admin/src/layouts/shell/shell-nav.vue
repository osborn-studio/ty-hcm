<script setup lang="ts">
// 五个入口。电脑在顶栏，手机固定在底部，是同一份内容，只换位置。
import type { ShellArea } from './nav';

import { OsIcon } from '#/components/os';
import { $t } from '#/locales';

defineProps<{
  /** 本人的入口，按顺序。 */
  areas: ShellArea[];
  /** 当前入口的代号。 */
  current?: string;
}>();
</script>
<template>
  <nav
    :aria-label="$t('osShell.main')"
    class="shell-nav"
    data-testid="main-nav"
  >
    <RouterLink
      v-for="area in areas"
      :key="area.key"
      :aria-current="area.key === current ? 'page' : undefined"
      :data-testid="`nav-${area.key}`"
      :to="area.pages[0]!"
    >
      <OsIcon :name="area.icon" />
      <span>{{ $t(`osShell.nav.${area.key}`) }}</span>
    </RouterLink>
  </nav>
</template>
<style scoped>
.shell-nav {
  display: flex;
  align-self: stretch;
  margin-left: var(--os-s2);

  /* 手机上五项平分底部，给机身底部的横条留位置。 */
  @media (width <= 760px) {
    position: fixed;
    right: 0;
    bottom: 0;
    left: 0;
    z-index: 200;
    padding-bottom: env(safe-area-inset-bottom);
    margin: 0;
    background: var(--os-surface);
    border-top: var(--os-bw) solid var(--os-line);
  }

  @media (width >= 761px) and (width <= 1180px) {
    margin: 0;
  }
}

.shell-nav a {
  display: flex;
  align-items: center;
  padding: 3px 14px 0;
  font-size: var(--os-t-md);
  color: var(--os-ink-2);
  white-space: nowrap;
  border-bottom: 3px solid transparent;

  @media (width <= 760px) {
    flex: 1;
    flex-direction: column;
    gap: 2px;
    justify-content: center;
    min-width: 0;
    height: var(--os-tab);
    padding: 0;
    font-size: var(--os-t-xs);
    border-top: 3px solid transparent;
    border-bottom: 0;
  }

  @media (width >= 761px) and (width <= 1180px) {
    padding: 3px 10px 0;
  }

  &:hover {
    color: var(--os-ink);
    background: var(--os-hover);
  }

  &:focus-visible {
    outline-offset: -4px;
  }

  &[aria-current] {
    font-weight: var(--os-w-bold);
    color: var(--os-ink);
    border-color: var(--os-ink);
  }
}

/* 图标只在手机底部出现。 */
.shell-nav a :deep(.os-icon) {
  display: none;

  @media (width <= 760px) {
    display: block;
  }
}
</style>
