<script setup lang="ts">
// 一行的动作：露一个主要的，其余点「更多」就地展开，再点或按 Esc 收起。
import type { Resource, Row } from './model';
import type { RowAction, RowPlan } from './row-actions';

import { nextTick, ref } from 'vue';

import { OsIcon } from '#/components/os';

import RowButton from './row-button.vue';
import { useWords } from './words';

defineProps<{
  /** 动作的文字。 */
  label: (action: RowAction) => string;
  /** 这一行的名称，读屏用来分清是谁的「更多」。 */
  name: string;
  /** 不能修改时的说明。 */
  note: string;
  /** 「更多」有没有展开。 */
  open: boolean;
  /** 露出和收起的动作。 */
  plan: RowPlan;
  /** 哪一类目录。 */
  resource: Resource;
  /** 这一行。 */
  row: Row;
}>();
const emit = defineEmits<{
  run: [action: RowAction];
  saved: [];
  toggle: [];
}>();
const w = useWords();
const opener = ref<HTMLButtonElement>();

// 收起以后焦点还给「更多」，键盘不会丢。
function fold() {
  emit('toggle');
  void nextTick(() => opener.value?.focus());
}
</script>
<template>
  <div class="row-menu">
    <div class="row-menu-main">
      <span v-if="note" class="row-menu-note">{{ note }}</span>
      <RowButton
        v-if="plan.main"
        :action="plan.main"
        :resource="resource"
        :row="row"
        :text="label(plan.main)"
        @run="emit('run', $event)"
        @saved="emit('saved')"
      />
      <button
        v-if="plan.more.length > 0"
        ref="opener"
        :aria-expanded="open"
        :aria-label="w('moreOf', { name })"
        class="row-menu-opener"
        data-testid="row-more"
        type="button"
        @click="emit('toggle')"
      >
        {{ w('more') }}<OsIcon name="down" small />
      </button>
    </div>
    <!-- 收起时仍留在页面里，只是看不见也走不到。 -->
    <div
      v-if="plan.more.length > 0"
      v-show="open"
      class="row-menu-rest"
      @keydown.esc.stop="fold"
    >
      <RowButton
        v-for="action in plan.more"
        :key="action"
        :action="action"
        :resource="resource"
        :row="row"
        :text="label(action)"
        @run="emit('run', $event)"
        @saved="emit('saved')"
      />
    </div>
  </div>
</template>
<style scoped>
.row-menu {
  display: grid;
  gap: var(--os-s2);
  justify-items: start;

  @media (width <= 760px) {
    justify-items: end;
  }
}

.row-menu-main {
  display: flex;
  gap: var(--os-s1);
  align-items: center;
}

.row-menu-note {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.row-menu-opener {
  display: inline-flex;
  gap: 2px;
  align-items: center;
  min-width: 44px;
  height: var(--os-ctl-s);
  padding: 0 var(--os-s2);
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
  border-radius: var(--os-r-md);

  &:hover {
    color: var(--os-ink);
    background: var(--os-hover);
  }

  & > svg {
    transition: transform 0.12s;
  }

  &[aria-expanded='true'] > svg {
    transform: rotate(180deg);
  }
}

/* 收起的动作排成一列，宽度取最长的一个。 */
.row-menu-rest {
  display: grid;
  gap: var(--os-s1);
  padding-bottom: var(--os-s1);
}
</style>
