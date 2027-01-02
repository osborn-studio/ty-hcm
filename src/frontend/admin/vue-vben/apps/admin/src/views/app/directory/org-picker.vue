<script setup lang="ts">
// 选组织：屏幕够宽时直接露出树，窄了收成一个按钮，写明现在选的是哪个。
import type { OrgNode } from './tree-rows';

import { nextTick, ref, watch } from 'vue';

import { OsIcon } from '#/components/os';

import OrgTree from './org-tree.vue';
import { branchKeys } from './tree-rows';

const props = defineProps<{
  /** 「全部组织」的文字。不传就必须选一个组织。 */
  all?: string;
  /** 现在选中的组织名。 */
  current?: string;
  /** 这棵树的名字。 */
  label: string;
  /** 看得到的组织。 */
  nodes: OrgNode[];
  /** 只在手机上收起，默认平板也收起。 */
  phoneOnly?: boolean;
  /** 测试编号前缀。 */
  prefix: string;
  /** 当前选中的组织。 */
  selected?: number;
}>();
const emit = defineEmits<{ select: [key?: number] }>();
/** 已展开的组织。 */
const open = defineModel<number[]>('open', { default: () => [] });

// 换了一批组织就全部展开，不用一层层点。
watch(
  () => props.nodes,
  (nodes) => (open.value = branchKeys(nodes)),
  { immediate: true },
);

const shown = ref(false); // 窄屏时有没有展开
const opener = ref<HTMLButtonElement>();

// 选完就收起，焦点回到按钮。宽屏时按钮不显示，焦点留在树上。
function choose(key?: number) {
  const folded = shown.value;
  shown.value = false;
  emit('select', key);
  if (folded) void nextTick(() => opener.value?.focus());
}
</script>
<template>
  <div class="org-picker" :class="{ 'org-picker-phone': phoneOnly }">
    <!-- 收起时的按钮，写清现在选的是哪个组织。 -->
    <button
      ref="opener"
      :aria-expanded="shown"
      class="org-picker-opener"
      :data-testid="`${prefix}-toggle`"
      type="button"
      @click="shown = !shown"
    >
      <span>{{ label }}</span>
      <strong>{{ current || all }}</strong>
      <OsIcon name="down" small />
    </button>
    <div class="org-picker-box" :class="{ 'is-shown': shown }">
      <slot></slot>
      <button
        v-if="all"
        :aria-pressed="!selected"
        class="org-picker-all"
        :data-testid="`${prefix}-all`"
        type="button"
        @click="choose()"
      >
        {{ all }}
      </button>
      <OrgTree
        v-if="nodes.length > 0"
        v-model:open="open"
        :label="label"
        :nodes="nodes"
        :prefix="prefix"
        :selected="selected"
        @select="choose"
      />
    </div>
  </div>
</template>
<style scoped>
/* 筛选用的树在平板上也收起，给表格让出宽度。 */
.org-picker:not(.org-picker-phone) {
  @media (width <= 1180px) {
    .org-picker-opener {
      display: flex;
    }

    .org-picker-box {
      margin-top: var(--os-s2);
    }

    .org-picker-box:not(.is-shown) {
      display: none;
    }
  }
}

/* 组织页的树只在手机上收起。 */
.org-picker-phone {
  @media (width <= 760px) {
    .org-picker-opener {
      display: flex;
    }

    .org-picker-box {
      margin-top: var(--os-s2);
    }

    .org-picker-box:not(.is-shown) {
      display: none;
    }
  }
}

/* 平时不显示，只有上面两种宽度才出现。 */
.org-picker-opener {
  display: none;
  gap: var(--os-s2);
  align-items: center;
  width: 100%;
  min-height: var(--os-ctl);
  padding: 0 var(--os-s3);
  text-align: left;
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);

  & > span {
    flex: none;
    color: var(--os-ink-2);
  }

  & > strong {
    flex: 1;
    min-width: 0;
    font-weight: var(--os-w-medium);
    overflow-wrap: anywhere;
  }
}

.org-picker-all {
  display: block;
  width: 100%;
  min-height: 36px;
  padding: 0 var(--os-s2) 0 28px;
  text-align: left;
  border-radius: var(--os-r-md);

  @media (width <= 760px) {
    min-height: 44px;
  }

  &:hover {
    background: var(--os-hover);
  }

  &[aria-pressed='true'] {
    font-weight: var(--os-w-bold);
    color: var(--os-action);
    background: var(--os-selected);
  }
}

/* 展开以后是一张卡片，和右边的清单同一种底色。 */
.org-picker-box {
  min-width: 0;
  padding: var(--os-s2);
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);
}
</style>
