<script setup lang="ts">
// 一页的骨架：返回、标题、一句说明、右上角动作，下面是内容和可选的右栏。
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue';

import { useBackLayer } from '#/layouts/back/layers';
import { barTitle, useFeishuPhone } from '#/stores/feishu/phone';

import OsIcon from './os-icon.vue';

const props = defineProps<{
  /** 返回哪里，写去处的名字。不传就不显示。 */
  back?: string;
  /** 标题下面的一句说明。 */
  description?: string;
  /** 页面标题，一页只有一个。 */
  title: string;
}>();
const emit = defineEmits<{ back: [] }>();

const heading = ref<HTMLElement>(); // 整页的标题
const from = document.activeElement; // 从哪里打开的
const inside = useFeishuPhone(); // 飞书标题栏已有标题和返回
const repeated = computed(() => inside.value && props.title === barTitle.value); // 标题栏已经写着同样的字

// 飞书手机的返回键和侧滑，与点页面上的返回相同。
useBackLayer(
  () => Boolean(props.back),
  () => emit('back'),
);

// 原按钮跟着清单藏起来了，焦点放到标题上，键盘从这一页开头走。
onMounted(() => {
  if (props.back) heading.value?.focus({ preventScroll: true });
});
// 返回后没有别处接住焦点，才还给原按钮。
onBeforeUnmount(() => {
  if (!props.back) return;
  void nextTick(() => {
    const lost = document.activeElement === document.body;
    if (lost && from instanceof HTMLElement)
      from.focus({ preventScroll: true });
  });
});
</script>
<template>
  <div class="os-page">
    <button
      v-if="back && !inside"
      class="os-page-back"
      type="button"
      @click="$emit('back')"
    >
      <OsIcon name="left" small />{{ back }}
    </button>
    <header
      class="os-page-head"
      :class="{
        'os-page-bare':
          repeated && !description && !$slots.description && !$slots.actions,
      }"
    >
      <div class="os-page-title">
        <h1
          ref="heading"
          :class="{ 'os-page-heard': repeated }"
          :tabindex="back ? -1 : undefined"
        >
          {{ title }}
        </h1>
        <p v-if="description || $slots.description">
          <slot name="description">{{ description }}</slot>
        </p>
      </div>
      <div v-if="$slots.actions" class="os-page-actions">
        <slot name="actions"></slot>
      </div>
    </header>
    <!-- 步骤条、筛选这类横贯整页的内容。 -->
    <slot name="top"></slot>
    <div v-if="$slots.aside" class="os-page-two">
      <div class="os-page-main"><slot></slot></div>
      <aside class="os-page-main"><slot name="aside"></slot></aside>
    </div>
    <div v-else class="os-page-main"><slot></slot></div>
  </div>
</template>
<style scoped>
.os-page {
  width: 100%;
  max-width: 1440px;
  padding: var(--os-s5) var(--os-s6) var(--os-s7);
  margin: 0 auto;
  color: var(--os-ink);

  @media (width <= 760px) {
    padding: var(--os-s4) var(--os-s4) var(--os-s6);
  }
}

.os-page-back {
  display: inline-flex;
  gap: 2px;
  align-items: center;
  min-height: 28px;
  margin-bottom: var(--os-s2);
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);

  @media (width <= 760px) {
    min-width: 44px;
    min-height: 44px;
    margin-bottom: 0;
  }

  &:hover {
    color: var(--os-ink);
    text-decoration: underline;
  }
}

.os-page-head {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s4);
  align-items: flex-start;
  margin-bottom: var(--os-s5);
}

.os-page-title {
  flex: 1;
  min-width: 0;
}

.os-page-title h1 {
  margin: 0;
  font-size: var(--os-t-xl);
  font-weight: var(--os-w-bold);
  line-height: var(--os-lh-tight);
  overflow-wrap: anywhere;
}

/* 飞书标题栏已经写着，页面上只留给读屏。 */
.os-page-title .os-page-heard {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip-path: inset(50%);
}

/* 标题收起来以后没有别的内容，不留空行。 */
.os-page-bare {
  margin-bottom: 0;
}

.os-page-title p {
  margin: 2px 0 0;
  color: var(--os-ink-2);
}

/* 手机上动作单独占一行，按钮平分宽度。 */
.os-page-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);

  @media (width <= 760px) {
    width: 100%;
  }
}

.os-page-actions > :deep(*) {
  @media (width <= 760px) {
    flex: 1;
  }
}

.os-page-main {
  display: flex;
  flex-direction: column;
  gap: var(--os-s4);
  min-width: 0;
}

/* 右栏宽度固定，屏幕窄了就排到下面。 */
.os-page-two {
  display: grid;
  grid-template-columns: minmax(0, 1fr) var(--os-aside);
  gap: 20px;
  align-items: start;

  @media (width <= 1180px) {
    grid-template-columns: minmax(0, 1fr);
    gap: var(--os-s4);
  }
}
</style>
