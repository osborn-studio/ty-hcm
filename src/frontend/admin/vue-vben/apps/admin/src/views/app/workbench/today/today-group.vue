<script setup lang="ts">
// 一组清单。事多时先列前几件，其余点一下再展开，不换页。
import type { TodayItem } from './rows';

import { computed, nextTick, ref } from 'vue';

import { Button } from 'ant-design-vue';

import { OsCard, OsList } from '#/components/os';

import TodayRow from './today-row.vue';
import { t } from './words';

const props = defineProps<{
  /** 排好顺序的事。 */
  items: TodayItem[];
  /** 这一组的名字。 */
  title: string;
  /** 公司业务日。 */
  today?: string;
}>();
defineEmits<{ open: [item: TodayItem] }>();

/** 一开始列几件。 */
const LIMIT = 8;
const expanded = ref(false); // 已展开全部
const body = ref<HTMLElement>(); // 展开后把焦点放到新出现的第一件
const shown = computed(() =>
  expanded.value ? props.items : props.items.slice(0, LIMIT),
);

/** 展开后按钮消失，焦点移到第一件新出现的事，键盘不会丢位置。 */
async function expand() {
  expanded.value = true;
  await nextTick();
  body.value?.querySelectorAll<HTMLElement>('li button')[LIMIT]?.focus();
}
</script>
<template>
  <OsCard :count="items.length" :title="title">
    <div ref="body">
      <OsList :label="title">
        <TodayRow
          v-for="item in shown"
          :key="item.id"
          :item="item"
          :today="today"
          @open="$emit('open', $event)"
        />
      </OsList>
      <Button
        v-if="items.length > shown.length"
        class="today-more"
        data-testid="today-more"
        @click="expand"
      >
        {{ t('more', { n: items.length - shown.length }) }}
      </Button>
    </div>
  </OsCard>
</template>
<style scoped>
.today-more {
  margin: var(--os-s2) 0;
}
</style>
