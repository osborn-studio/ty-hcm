<script setup lang="ts">
// 印章和系统名。配置了别的系统地址时可以点开切换，否则点了回今日。
// 飞书手机里只有能切换系统时才留着，当作切换按钮用。
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@vben-core/shadcn-ui';

import { OsIcon } from '#/components/os';
import { $t } from '#/locales';
import { useFeishuPhone } from '#/stores/feishu/phone';
import { systemName, systemSeal } from '#/theme/pending';

import { systemLinks } from './systems';

defineProps<{
  /** 本人的首页，没有入口的人不给链接。 */
  home?: string;
}>();

const links = systemLinks();
const inside = useFeishuPhone(); // 系统名交给飞书标题栏，页面不再重复
</script>
<template>
  <DropdownMenu v-if="links.length > 0">
    <DropdownMenuTrigger
      :aria-label="$t('osShell.systems')"
      class="shell-brand"
    >
      <span class="shell-seal">{{ systemSeal }}</span>
      <span class="shell-name">{{ systemName }}</span>
      <OsIcon name="down" small />
    </DropdownMenuTrigger>
    <DropdownMenuContent align="start">
      <DropdownMenuItem v-for="link in links" :key="link.url" as-child>
        <a :href="link.url" class="shell-item">{{ link.name }}</a>
      </DropdownMenuItem>
    </DropdownMenuContent>
  </DropdownMenu>
  <component
    :is="home ? 'RouterLink' : 'span'"
    v-else-if="!inside"
    :aria-label="home ? `${systemName} ${$t('osShell.home')}` : undefined"
    :to="home"
    class="shell-brand"
  >
    <span aria-hidden="true" class="shell-seal">{{ systemSeal }}</span>
    <span class="shell-name">{{ systemName }}</span>
  </component>
</template>
<style scoped>
.shell-brand {
  display: flex;
  flex: none;
  gap: var(--os-s2);
  align-items: center;
  min-width: var(--os-ctl);
  height: var(--os-ctl);
  padding: 0 var(--os-s1);
  font-size: var(--os-t-md);
  font-weight: var(--os-w-bold);
  color: var(--os-ink);
  white-space: nowrap;
  border-radius: var(--os-r-md);

  @media (width <= 760px) {
    justify-content: center;
    padding: 0;
  }
}

a.shell-brand:hover,
button.shell-brand:hover {
  background: var(--os-hover);
}

.shell-seal {
  display: grid;
  flex: none;
  place-items: center;
  width: 28px;
  height: 28px;
  font-size: 16px;
  line-height: 1;
  color: var(--os-on-sys);
  background: var(--os-sys-hrm);
  border-radius: var(--os-r-sm);
}

/* 手机上只留印章，名称由链接的说明读出。 */
.shell-name {
  @media (width <= 760px) {
    display: none;
  }
}
</style>
