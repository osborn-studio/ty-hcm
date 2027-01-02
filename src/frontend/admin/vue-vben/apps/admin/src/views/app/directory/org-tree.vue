<script setup lang="ts">
// 组织树：每深一层缩一格，当前选中用浅蓝底，方向键能走完。
import type { OrgNode } from './tree-rows';

import { computed, nextTick, ref, watch } from 'vue';

import { OsIcon } from '#/components/os';

import { treeMove, treeRows } from './tree-rows';

const props = defineProps<{
  /** 这棵树的名字，读屏用。 */
  label: string;
  /** 看得到的组织。 */
  nodes: OrgNode[];
  /** 每一行测试编号的前缀。 */
  prefix: string;
  /** 当前选中的组织。 */
  selected?: number;
}>();
const emit = defineEmits<{ select: [key: number] }>();
/** 已展开的组织。 */
const open = defineModel<number[]>('open', { default: () => [] });

const tree = ref<HTMLElement>();
const rows = computed(() => treeRows(props.nodes, new Set(open.value)));
// 整棵树只占一个 Tab 位，落在当前走到的那一行。
const active = ref(props.selected);
watch(
  () => props.selected,
  (key) => (active.value = key),
);
const entry = computed(() =>
  rows.value.some((row) => row.key === active.value)
    ? active.value
    : rows.value[0]?.key,
);

// 展开或收起一行，其他行不受影响。
function toggle(key: number) {
  open.value = open.value.includes(key)
    ? open.value.filter((id) => id !== key)
    : [...open.value, key];
}

// 选中以后焦点也留在这一行。
function choose(key: number) {
  active.value = key;
  emit('select', key);
}

// 走到哪一行就把焦点放到哪一行。
async function focus(key: number) {
  active.value = key;
  await nextTick();
  tree.value?.querySelector<HTMLElement>('[tabindex="0"]')?.focus();
}

// 回车和空格选中，其余方向键交给统一的走法。
function press(event: KeyboardEvent, key: number) {
  if (event.key === 'Enter' || event.key === ' ') {
    event.preventDefault();
    choose(key);
    return;
  }
  // 走到哪一行、展不展开由 treeMove 定，这里只照做。
  const move = treeMove(event.key, rows.value, key);
  if (!move) return;
  event.preventDefault();
  if ('toggle' in move && move.toggle) toggle(move.toggle);
  if ('focus' in move && move.focus) void focus(move.focus);
}
</script>
<template>
  <ul ref="tree" :aria-label="label" class="org-tree" role="tree">
    <li
      v-for="row in rows"
      :key="row.key"
      :aria-expanded="row.leaf ? undefined : row.open"
      :aria-level="row.depth + 1"
      :aria-posinset="row.place"
      :aria-selected="row.key === selected"
      :aria-setsize="row.size"
      :data-testid="`${prefix}-${row.key}`"
      :style="{ '--org-depth': row.depth }"
      :tabindex="row.key === entry ? 0 : -1"
      role="treeitem"
      @click="choose(row.key)"
      @keydown="press($event, row.key)"
    >
      <!-- 箭头只管展开收起，键盘用左右键，不单独占 Tab 位。 -->
      <span
        v-if="!row.leaf"
        aria-hidden="true"
        class="org-tree-arrow"
        @click.stop="toggle(row.key)"
      >
        <OsIcon :name="row.open ? 'down' : 'right'" small />
      </span>
      <!-- 没有下级的也留出箭头的位置，名称才对得齐。 -->
      <span v-else class="org-tree-arrow"></span>
      <span class="org-tree-name">{{ row.title }}</span>
    </li>
  </ul>
</template>
<style scoped>
.org-tree {
  padding: 0;
  margin: 0;
  list-style: none;
}

/* 每深一层缩 20，手机上一行够手指点。 */
.org-tree li {
  display: flex;
  align-items: center;
  min-height: 36px;
  padding-right: var(--os-s2);
  padding-left: calc(var(--org-depth) * 20px);
  cursor: pointer;
  border-radius: var(--os-r-md);

  @media (width <= 760px) {
    min-height: 44px;
  }

  &:hover {
    background: var(--os-hover);
  }

  &[aria-selected='true'] {
    font-weight: var(--os-w-bold);
    color: var(--os-action);
    background: var(--os-selected);
  }
}

.org-tree-arrow {
  display: inline-flex;
  flex: none;
  align-items: center;
  align-self: stretch;
  justify-content: center;
  width: 28px;
  color: var(--os-ink-2);

  @media (width <= 760px) {
    width: 44px;
  }
}

.org-tree-name {
  min-width: 0;
  padding: var(--os-s1) 0;
  overflow-wrap: anywhere;
}
</style>
