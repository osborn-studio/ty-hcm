<script setup lang="ts">
// 一件事一行：第一行写要做什么，第二行写日期、进度和门店，右边一个按钮。
import type { TodayItem } from './rows';

import { computed } from 'vue';

import { Button } from 'ant-design-vue';

import { personnelLabel } from '#/api';
import { OsRow, OsStatus } from '#/components/os';

import { dateText, t, titleOf, waitingText } from './words';

const props = defineProps<{
  /** 这件事。 */
  item: TodayItem;
  /** 公司业务日。 */
  today?: string;
}>();
defineEmits<{ open: [item: TodayItem] }>();

const title = computed(() => titleOf(props.item));
const date = computed(() => dateText(props.item, props.today));
const go = computed(() => t(`go.${props.item.task}`));
// 只有等别人的和卡住的要写进度，轮到我的看标题就够了。
const progress = computed(() => {
  const { group, progress: value, task } = props.item;
  return value && (group === 'wait' || task === 'stuck')
    ? personnelLabel('progress', value)
    : '';
});
</script>
<template>
  <OsRow>
    {{ title }}
    <template #meta>
      <OsStatus v-if="date?.kind" :kind="date.kind">{{ date.text }}</OsStatus>
      <span v-else-if="date">{{ date.text }}</span>
      <!-- 卡住的是出错，用红色图形；正常等待只用文字。 -->
      <OsStatus v-if="progress && item.task === 'stuck'" kind="bad">
        {{ progress }}
      </OsStatus>
      <span v-else-if="progress && item.task !== 'handover'">
        {{ progress }}
      </span>
      <span v-if="item.task === 'handover'">
        {{ t('handover', item.handover) }}
      </span>
      <span v-if="item.group === 'wait'">{{ waitingText(item) }}</span>
      <span v-if="item.place">{{ item.place }}</span>
    </template>
    <template #action>
      <Button
        :aria-label="t('named', { go, title })"
        @click="$emit('open', item)"
      >
        {{ go }}
      </Button>
    </template>
  </OsRow>
</template>
