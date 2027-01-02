<script setup lang="ts">
// 收起的一段内容，点开才渲染。收起时里面没有可聚焦的控件，抽屉里按 Tab 才不会跑出去。
import { ref } from 'vue';

defineProps<{
  /** 收起时看到的那一行。 */
  title: string;
}>();
const opened = ref(false);

/** 以浏览器的展开状态为准，键盘和鼠标都走这里。 */
function sync(event: Event) {
  opened.value = (event.currentTarget as HTMLDetailsElement).open;
}
</script>
<template>
  <details class="access-more" @toggle="sync">
    <summary>{{ title }}</summary>
    <slot v-if="opened"></slot>
  </details>
</template>
<style scoped src="../../access/access.css"></style>
