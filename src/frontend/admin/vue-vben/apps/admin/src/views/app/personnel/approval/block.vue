<script setup lang="ts">
// 面板里的一段：小标题加内容。原件并排，勾选项竖排，几组资料之间用细线分开。
defineProps<{
  layout?: 'grid' | 'lines' | 'stack'; // 并排、细线分组或竖排，不传时按原样排
  title?: string; // 已翻译的小标题
}>();
</script>

<template>
  <section>
    <h3 v-if="title" class="desk-block-title">{{ title }}</h3>
    <div :class="layout && `desk-block-${layout}`"><slot></slot></div>
  </section>
</template>

<style scoped>
.desk-block-title {
  margin: 0 0 var(--os-s2);
  font-size: 16px;
  font-weight: var(--os-w-bold);
  line-height: var(--os-lh-tight);
}

/* 手机放不下两张时自动变成一列。 */
.desk-block-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(240px, 100%), 1fr));
  gap: var(--os-s3);
}

.desk-block-stack {
  display: flex;
  flex-direction: column;
  gap: var(--os-s2);
}

/* 同类的几组资料用线分开，不再套卡片。 */
.desk-block-lines > :deep(* + *) {
  padding-top: var(--os-s2);
  margin-top: var(--os-s2);
  border-top: var(--os-bw) solid var(--os-line);
}

/* 勾选和单选整行都能点，手机上够手指按。 */
.desk-block-stack :deep(:is(.ant-checkbox-wrapper, .ant-radio-wrapper)) {
  margin-inline-start: 0;

  @media (width <= 760px) {
    align-items: center;
    min-height: var(--os-ctl);
  }
}
</style>
