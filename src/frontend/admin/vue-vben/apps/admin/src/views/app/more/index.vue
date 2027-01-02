<script setup lang="ts">
// 更多：五个入口放不下的页面，加上明暗和语言。没有下发的页面不会出现。
import { computed } from 'vue';
import { useRouter } from 'vue-router';

import { useAccessStore } from '@vben/stores';

import { OsCard, OsPage, OsSegment } from '#/components/os';
import { morePages } from '#/layouts/shell/nav';
import { useDisplay } from '#/layouts/shell/use-display';
import { pageName, useShell } from '#/layouts/shell/use-shell';
import { $t } from '#/locales';

import MoreLink from './more-link.vue';

defineOptions({ name: 'More' });

const router = useRouter();
const access = useAccessStore();
const { allowed, pages } = useShell();
const { locale, mode, setLocale, setMode } = useDisplay();

// 账套页平时不在菜单里，只有后端下发了地址才给链接。
const books = computed(
  () =>
    access.accessCodes.includes('hcm:books:enabled') &&
    router.getRoutes().some((row) => row.path === '/app/books'),
);
const others = computed(() => {
  const rest = morePages(allowed.value);
  return pages.value.filter((page) => rest.includes(page.path));
});
const modes = computed(() =>
  (['light', 'dark'] as const).map((value) => ({
    label: $t(`osShell.more.${value}`),
    value,
  })),
);
// 语言用各自的写法，看不懂当前语言的人也能换回来。
const languages = [
  { label: '中文', value: 'zh-CN' as const },
  { label: 'English', value: 'en-US' as const },
];
</script>
<template>
  <OsPage
    :description="$t('osShell.more.description')"
    :title="$t('osShell.more.title')"
  >
    <OsCard :title="$t('osShell.more.pages')">
      <ul v-if="others.length > 0 || books" class="more-list">
        <MoreLink
          v-for="page in others"
          :key="page.path"
          :name="pageName(page)"
          :to="page.path"
        />
        <MoreLink
          v-if="books"
          :hint="$t('osShell.more.books')"
          :name="$t('osShell.pages.books')"
          to="/app/books"
        />
      </ul>
      <p v-else>{{ $t('osShell.more.none') }}</p>
    </OsCard>
    <OsCard :title="$t('osShell.more.display')">
      <div class="more-set">
        <span>{{ $t('osShell.more.mode') }}</span>
        <OsSegment
          :label="$t('osShell.more.mode')"
          :model-value="mode"
          :options="modes"
          @update:model-value="setMode"
        />
      </div>
      <div class="more-set">
        <span>{{ $t('osShell.more.language') }}</span>
        <OsSegment
          :label="$t('osShell.more.language')"
          :model-value="locale"
          :options="languages"
          @update:model-value="setLocale"
        />
      </div>
    </OsCard>
  </OsPage>
</template>
<style scoped>
.more-list {
  padding: 0;
  margin: 0;
  list-style: none;
}

.more-set {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2) var(--os-s4);
  align-items: center;
  justify-content: space-between;
  padding: var(--os-s2) 0;
}
</style>
