<script setup lang="ts">
// 沿用 Holo 13292f8c 的 permission/role 路由，授权目录由当前登录上下文提供。
import DirectoryPage from '#/views/app/directory/directory-page.vue';

import RoleDrawer from './role-drawer.vue';
</script>

<template>
  <DirectoryPage resource="role" :fields="RoleDrawer" />
</template>
