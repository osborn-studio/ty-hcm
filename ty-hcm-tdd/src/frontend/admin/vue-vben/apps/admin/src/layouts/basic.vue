<script lang="ts" setup>
import { BasicLayout, UserDropdown } from '@vben/layouts';
import { useUserStore } from '@vben/stores';

import { useAuthStore } from '#/stores';
import BookSwitch from '#/views/app/books/book-switch.vue';

const authStore = useAuthStore();
const userStore = useUserStore();

/** 用户主动退出时不保留原页面地址。 */
function handleLogout() {
  return authStore.logout(false);
}
</script>

<template>
  <BasicLayout @clear-preferences-and-logout="handleLogout">
    <template #header-right-10><BookSwitch /></template>
    <template #user-dropdown>
      <UserDropdown
        avatar="/hcm.svg"
        :menus="[]"
        :text="userStore.userInfo?.realname || userStore.userInfo?.username"
        @logout="handleLogout"
      />
    </template>
  </BasicLayout>
</template>
