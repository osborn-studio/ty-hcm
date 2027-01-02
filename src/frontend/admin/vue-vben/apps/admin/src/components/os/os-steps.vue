<script setup lang="ts">
// 步骤条：电脑上全部横排。手机只显示当前一步，点开看全部，竖着排。
import { computed, ref, useId } from 'vue';

import { $t } from '@vben/locales';

import OsIcon from './os-icon.vue';

/** 一步。 */
export interface OsStep {
  /** 步骤编号，不重复。 */
  key: string;
  /** 轮到谁、什么时候办的。 */
  note?: string;
  /** 办完、正在办、还没到。 */
  state: 'done' | 'now' | 'wait';
  /** 步骤名称。 */
  title: string;
}

const props = defineProps<{
  /** 步骤条名称，读屏用。 */
  label: string;
  /** 按先后排好的步骤。 */
  steps: readonly OsStep[];
}>();

const open = ref(false);
const id = useId();
// 全部办完时没有当前一步，手机上写最后一步。
const current = computed(
  () => props.steps.find((step) => step.state === 'now') ?? props.steps.at(-1),
);
const position = computed(() =>
  current.value ? props.steps.indexOf(current.value) + 1 : 0,
);
</script>
<template>
  <div class="os-steps" :class="{ 'os-steps-open': open }">
    <button
      v-if="current"
      :aria-controls="id"
      :aria-expanded="open"
      class="os-steps-brief"
      type="button"
      @click="open = !open"
    >
      <span class="os-steps-text">
        <strong>{{ position }}/{{ steps.length }} {{ current.title }}</strong>
        <span v-if="current.note">{{ current.note }}</span>
      </span>
      <span class="os-steps-all">{{ $t('os.steps.all') }}</span>
      <OsIcon name="down" small />
    </button>
    <ol :id="id" :aria-label="label" class="os-steps-list">
      <li
        v-for="step in steps"
        :key="step.key"
        :aria-current="step.state === 'now' ? 'step' : undefined"
        :class="`os-step-${step.state}`"
      >
        <span class="os-step-dot">
          <OsIcon v-if="step.state === 'done'" name="done" small />
        </span>
        <strong>{{ step.title }}</strong>
        <span v-if="step.state !== 'wait'" class="sr-only">
          {{ $t(step.state === 'now' ? 'os.steps.now' : 'os.steps.done') }}
        </span>
        <span v-if="step.note" class="os-step-note">{{ step.note }}</span>
      </li>
    </ol>
  </div>
</template>
<style scoped>
.os-steps-brief {
  display: none;

  @media (width <= 760px) {
    display: flex;
    gap: var(--os-s2);
    align-items: center;
    width: 100%;
    min-height: var(--os-row);
    padding: var(--os-s2) var(--os-s4);
    color: var(--os-ink);
    text-align: left;
    background: var(--os-surface);
    border: var(--os-bw) solid var(--os-line);
    border-radius: var(--os-r-lg);
  }
}

.os-steps-list {
  display: flex;
  padding: 0;
  margin: 0;
  list-style: none;

  /* 收起时整段不显示，读屏也不会读到。 */
  @media (width <= 760px) {
    display: none;
  }
}

/* 圆点在上，文字在下，中间用线连起来。 */
.os-steps-list li {
  position: relative;
  flex: 1;
  min-width: 0;
  padding: 34px var(--os-s2) 0 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);

  @media (width <= 760px) {
    min-height: 52px;
    padding: 0 0 var(--os-s4) 40px;
  }
}

.os-steps-list li::before {
  position: absolute;
  top: 12px;
  right: 0;
  left: 0;
  height: 2px;
  content: '';
  background: var(--os-line);

  @media (width <= 760px) {
    inset: 0 auto 0 12px;
    width: 2px;
    height: auto;
  }
}

.os-steps-list li:last-child::before {
  display: none;
}

.os-steps-list strong {
  display: block;
  font-weight: var(--os-w-medium);
  color: var(--os-ink);
}

.os-step-note {
  display: block;
  overflow-wrap: anywhere;
}

.os-step-dot {
  position: absolute;
  top: 0;
  left: 0;
  z-index: 1;
  display: grid;
  place-items: center;
  width: 26px;
  height: 26px;
  background: var(--os-surface);
  border: 2px solid var(--os-line-control);
  border-radius: 50%;
}

/* 办完的实心带勾，正在办的粗圈。 */
.os-step-done .os-step-dot {
  color: var(--os-surface);
  background: var(--os-ink);
  border-color: var(--os-ink);
}

.os-steps-list .os-step-done::before {
  background: var(--os-ink);
}

.os-step-now .os-step-dot {
  border: 7px solid var(--os-ink);
}

.os-steps-list .os-step-now strong {
  font-weight: var(--os-w-bold);
}

.os-steps-text {
  flex: 1;
  min-width: 0;
}

.os-steps-text strong,
.os-steps-text span {
  display: block;
}

.os-steps-text span,
.os-steps-all {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.os-steps-open .os-steps-brief svg {
  transform: rotate(180deg);
}

.os-steps-open .os-steps-list {
  @media (width <= 760px) {
    display: flex;
    flex-direction: column;
    margin-top: var(--os-s4);
  }
}
</style>
