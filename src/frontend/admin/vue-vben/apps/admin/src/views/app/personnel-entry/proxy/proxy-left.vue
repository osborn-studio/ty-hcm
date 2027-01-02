<script setup lang="ts">
// 还差什么：分组列出，点一项就跳到那里。
import type { MissingGroup } from './missing';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import OsCard from '../../../../components/os/os-card.vue';
import OsStatus from '../../../../components/os/os-status.vue';
import { itemLabel } from './missing';

const props = defineProps<{
  groups: MissingGroup[]; // 校验给出的缺项
  meeting: boolean; // 当面核对
}>();
defineEmits<{ locate: [key: string, group: string] }>();
const count = computed(() =>
  props.groups.reduce((sum, group) => sum + group.items.length, 0),
);
</script>

<template>
  <OsCard
    class="proxy-left"
    :count="count ? $t('osEntry.proxy.leftCount', { n: count }) : undefined"
    :title="$t('osEntry.proxy.left')"
  >
    <OsStatus v-if="count === 0" kind="good">
      {{ $t(`osEntry.proxy.${meeting ? 'metNone' : 'leftNone'}`) }}
    </OsStatus>
    <!-- 组名在前，缺的项目是能点的按钮。 -->
    <ul v-else class="proxy-left-list">
      <li v-for="group in groups" :key="group.key">
        <span>{{ $t(`osEntry.proxy.${group.key}`) }}</span>
        <!-- 名称带下划线，点了会滚到那一项 -->
        <div>
          <button
            v-for="item in group.items"
            :key="item"
            type="button"
            @click="$emit('locate', item, group.key)"
          >
            {{ itemLabel(item) }}
          </button>
        </div>
      </li>
    </ul>
  </OsCard>
</template>

<style scoped>
/* 去掉列表默认的圆点和缩进 */
.proxy-left-list {
  padding: 0;
  margin: 0;
  list-style: none;
}

/* 组名一列、缺项一列，对齐了好扫 */
.proxy-left-list li {
  display: grid;
  grid-template-columns: 8em 1fr;
  gap: var(--os-s2);
  align-items: baseline;
  padding: var(--os-s1) 0;

  /* 每一项已有 44 高，不再另留上下空。 */
  @media (width <= 760px) {
    padding: 0;
  }
}

.proxy-left-list span {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

/* 缺项多时换行 */
.proxy-left-list div {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s1) var(--os-s4);

  @media (width <= 760px) {
    row-gap: 0;
  }
}

/* 带下划线的文字按钮，手机上高 44。 */
.proxy-left-list button {
  padding: 0;
  color: var(--os-ink);
  text-align: left;
  text-decoration: underline;
  text-underline-offset: 3px;
  cursor: pointer;
  background: none;
  border: 0;

  @media (width <= 760px) {
    min-width: var(--os-ctl);
    min-height: var(--os-ctl);
  }
}
</style>
