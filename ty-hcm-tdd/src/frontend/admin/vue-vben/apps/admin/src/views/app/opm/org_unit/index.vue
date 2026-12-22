<script lang="ts" setup>
// Holo 13292f8c 的组织列表与编辑入口复用统一目录页，保留专用字段。
import DirectoryPage from '#/views/app/directory/directory-page.vue';

import OrgDrawer from './org-drawer.vue';
</script>

<template>
  <DirectoryPage resource="org" :fields="OrgDrawer" />
</template>
