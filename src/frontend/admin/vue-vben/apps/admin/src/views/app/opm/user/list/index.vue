<script setup lang="ts">
// 沿用 Holo 13292f8c 的 opm/user/list 路由及用户抽屉，分支筛选交给共用目录页。
import DirectoryPage from '#/views/app/directory/directory-page.vue';

import UserDrawer from './user-drawer.vue';
</script>

<template>
  <DirectoryPage resource="user" :fields="UserDrawer" />
</template>
