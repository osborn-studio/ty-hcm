<script setup lang="ts">
// 更多：五个入口放不下的页面，加上明暗和语言。没有下发的页面不会出现。
import { computed, ref } from 'vue';
import { useRouter } from 'vue-router';

import { useAccessStore } from '@vben/stores';

import { OsCard, OsPage, OsSegment } from '#/components/os';
import FeishuUnlink from '#/layouts/feishu-unlink.vue';
import { morePages, selfArea } from '#/layouts/shell/nav';
import { useDisplay } from '#/layouts/shell/use-display';
import { useSelfMenus } from '#/layouts/shell/use-self-menus';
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
// 本人的两页和自助项放在一起，其余页面另成一组。
const rest = computed(() => {
  const paths = morePages(allowed.value);
  return pages.value.filter((page) => paths.includes(page.path));
});
const own = computed(() => selfArea(allowed.value));
const mine = computed(() =>
  rest.value.filter((page) => own.value.includes(page.path)),
);
const others = computed(() =>
  rest.value.filter((page) => !own.value.includes(page.path)),
);
const unlink = ref<InstanceType<typeof FeishuUnlink>>(); // 本人解绑弹窗
const actions = useSelfMenus(() => unlink.value?.open()); // 与头像菜单相同的几项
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
    <!-- 修改密码谁都有，这一组总在。 -->
    <OsCard :title="$t('osShell.nav.self')">
      <ul class="more-list">
        <MoreLink
          v-for="page in mine"
          :key="page.path"
          :name="pageName(page)"
          :to="page.path"
        />
        <MoreLink
          v-for="action in actions"
          :key="action.text"
          :name="action.text"
          @choose="action.handler"
        />
      </ul>
      <FeishuUnlink ref="unlink" />
    </OsCard>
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
