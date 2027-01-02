<script setup lang="ts">
// 组织待办：工作台首页换成人事清单的人，在这里办组织变更。内容和规则全部沿用工作台，不另写一份。
import Workbench from '../../workbench/index.vue';

defineOptions({ name: 'OrganizationDesk' });
</script>
<template>
  <Workbench org />
</template>
