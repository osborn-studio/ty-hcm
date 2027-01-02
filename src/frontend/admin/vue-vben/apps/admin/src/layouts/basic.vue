<script lang="ts" setup>
// 外框：一条顶栏，手机再加一条底栏。菜单由后端按权限下发，这里只管摆放。
import { computed, onBeforeUnmount, ref, watchEffect } from 'vue';

import { Languages, MoonStar, Sun } from '@vben/icons';
import { BasicLayout, UserDropdown } from '@vben/layouts';
import { useUserStore } from '@vben/stores';

import { useMediaQuery } from '@vueuse/core';

import { $t } from '#/locales';
import { useAuthStore } from '#/stores';
import BookSwitch from '#/views/app/books/book-switch.vue';

import FeishuUnlink from './feishu-unlink.vue';
import { watchDialogs } from './shell/dialogs';
import ShellBrand from './shell/shell-brand.vue';
import ShellFind from './shell/shell-find.vue';
import ShellNav from './shell/shell-nav.vue';
import ShellStart from './shell/shell-start.vue';
import ShellSub from './shell/shell-sub.vue';
import { startPages } from './shell/start';
import { useDisplay } from './shell/use-display';
import { useSelfMenus } from './shell/use-self-menus';
import { useShell } from './shell/use-shell';

const authStore = useAuthStore();
const userStore = useUserStore();
const { allowed, areas, current, pages, route, siblings, working } = useShell();
const { locale, mode, setLocale, setMode } = useDisplay();
const isPhone = useMediaQuery('(max-width: 760px)');

// 待入职的人没有成员资料，头像里写菜单的名字。
const person = computed(
  () =>
    userStore.userInfo?.realname ||
    userStore.userInfo?.username ||
    $t('osShell.me.open'),
);
const me = ref<HTMLElement>(); // 本人菜单的外层
const unlink = ref<InstanceType<typeof FeishuUnlink>>(); // 本人解绑弹窗
const mine = useSelfMenus(() => unlink.value?.open()); // 按开关出现的自助项
// 一项都办不了的人不显示新建。
const canStart = computed(() =>
  startPages.some((path) => allowed.value.includes(path)),
);
const display = computed(() => [
  {
    handler: () => setMode(mode.value === 'dark' ? 'light' : 'dark'),
    icon: mode.value === 'dark' ? Sun : MoonStar,
    text: $t(mode.value === 'dark' ? 'osShell.me.light' : 'osShell.me.dark'),
  },
  {
    handler: () => setLocale(locale.value === 'zh-CN' ? 'en-US' : 'zh-CN'),
    icon: Languages,
    text: $t('osShell.me.language'),
  },
]);

// 侧栏挂在页面最外层，也要知道底栏占了多高。没有底栏时仍要让开手机底部的横条。
watchEffect(() => {
  const shown = isPhone.value && areas.value.length > 0;
  const safe = 'env(safe-area-inset-bottom, 0px)';
  document.documentElement.style.setProperty(
    '--os-tabbar',
    shown ? `calc(var(--os-tab) + ${safe})` : safe,
  );
});

// 框架的头像按钮只有两个字，补上完整的读屏名称。
watchEffect(
  () =>
    me.value
      ?.querySelector('button')
      ?.setAttribute('aria-label', `${$t('osShell.me.open')} ${person.value}`),
  { flush: 'post' },
);

// 所有页面的弹窗和侧栏共用一套焦点规则。
onBeforeUnmount(
  watchDialogs(() => ({
    close: $t('osShell.dialog.close'),
    size: $t('osShell.dialog.size'),
  })),
);

/** 键盘使用者可以跳过顶栏。 */
function skip() {
  const main = document.querySelector<HTMLElement>('.shell-body main');
  main?.setAttribute('tabindex', '-1');
  main?.focus();
}

/** 用户主动退出时不保留原页面地址。 */
function handleLogout() {
  return authStore.logout(false);
}
</script>

<template>
  <div class="shell">
    <button class="shell-skip" type="button" @click="skip">
      {{ $t('osShell.skip') }}
    </button>
    <!-- 不用页头标签，免得和页面自己的标题区混在一起。 -->
    <div class="shell-top" role="banner">
      <ShellBrand :home="working ? areas[0]?.pages[0] : undefined" />
      <ShellNav
        v-if="areas.length > 0"
        :areas="areas"
        :current="current?.key"
      />
      <ShellFind v-if="working" :pages="pages" />
      <div v-else class="shell-gap"></div>
      <BookSwitch />
      <ShellStart v-if="canStart" :allowed="allowed" />
      <div ref="me" class="shell-me">
        <!-- 先是本人自助的几项，再是明暗和语言。 -->
        <UserDropdown
          :menus="[...mine, ...display]"
          :text="person"
          @logout="handleLogout"
        />
        <FeishuUnlink ref="unlink" />
      </div>
    </div>
    <ShellSub
      v-if="current && siblings.length > 0"
      :label="$t(`osShell.nav.${current.key}`)"
      :pages="siblings"
      :path="route.path"
    />
    <div class="shell-body">
      <BasicLayout @clear-preferences-and-logout="handleLogout" />
    </div>
  </div>
</template>
<style scoped>
.shell {
  display: flex;
  flex-direction: column;
  min-height: 100vh;
  min-height: 100dvh;
  padding-bottom: var(--os-tabbar);
  background: var(--os-bg);
}

.shell-top {
  position: sticky;
  top: 0;
  z-index: 200;
  display: flex;
  gap: var(--os-s3);
  align-items: center;
  height: var(--os-bar);
  padding: 0 var(--os-s6);
  background: var(--os-surface);
  border-bottom: var(--os-bw) solid var(--os-line);

  /* 账套换到第二行，仍跟着顶栏一直看得见。 */
  @media (width <= 760px) {
    flex-wrap: wrap;
    gap: 6px var(--os-s2);
    height: auto;
    min-height: var(--os-bar);
    padding: 6px var(--os-s4) 0;
  }

  @media (width >= 761px) and (width <= 1180px) {
    gap: var(--os-s2);
    padding: 0 var(--os-s4);
  }
}

.shell-gap {
  flex: 1;
}

/* 本人菜单用框架的部件，这里只补足点击区，并去掉没有含义的绿点。 */
.shell-me :deep(button > div) {
  display: grid;
  place-items: center;
  width: var(--os-ctl);
  height: var(--os-ctl);
  padding: 0;
  margin: 0;
}

.shell-me :deep(.bg-green-500) {
  display: none;
}

/* 框架的回到顶部按钮没有名称，手机上还会压住底栏，这里不显示。 */
.shell-body :deep(button:has(> .lucide-arrow-up-to-line)) {
  display: none;
}

/* 内容区占满剩下的高度。 */
.shell-body {
  display: flex;
  flex: 1;
  min-width: 0;
}

/* 框架外层原来会裁成自己的滚动区，页面底部的办理栏就贴不住。只裁切，不另起滚动。
   改成只裁切后宽度会被内容撑开，所以要写明可以收窄。 */
.shell-body :deep(> div > .overflow-hidden) {
  min-width: 0;
  overflow: clip;
}

/* 平时看不见，键盘走到时出现在左上角。 */
.shell-skip {
  position: fixed;
  top: var(--os-s2);
  left: var(--os-s2);
  z-index: 300;
  height: var(--os-ctl);
  padding: 0 var(--os-s4);
  color: var(--os-on-action);
  background: var(--os-action);
  border-radius: var(--os-r-md);
  transform: translateY(-200%);

  &:focus {
    transform: none;
  }
}
</style>
