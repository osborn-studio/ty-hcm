<script lang="ts" setup>
// Holo 13292f8c 的岗位列表与编辑入口复用统一目录页，保留专用字段。
import DirectoryPage from '#/views/app/directory/directory-page.vue';

import PositionDrawer from './position-drawer.vue';
</script>

<template>
  <DirectoryPage resource="position" :fields="PositionDrawer" />
</template>
