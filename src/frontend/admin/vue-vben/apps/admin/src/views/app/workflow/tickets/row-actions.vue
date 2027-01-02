<script setup lang="ts">
// 一行先露一个动作，其余收进「更多」。动作本身由业务页按授权给出。
import { computed } from 'vue';

import { Button, Dropdown, Menu, MenuItem } from 'ant-design-vue';

import { OsIcon } from '#/components/os';

import { say } from './text';

// 一个可办的动作。
export interface RowAction {
  danger?: boolean; // 删除这类不能恢复的动作
  key: string; // 业务动作编号
  label: string; // 按钮文字
}
const props = defineProps<{
  actions: readonly RowAction[]; // 第一个直接露出
  name?: string; // 这一行是谁的，读屏用
  spread?: boolean; // 电脑表格有位置时全部列出
}>();
const emit = defineEmits<{ choose: [key: string] }>();

// 直接露出的和收起来的两组。
const shown = computed(() =>
  props.spread ? props.actions : props.actions.slice(0, 1),
);
const rest = computed(() => (props.spread ? [] : props.actions.slice(1)));
</script>
<template>
  <div v-if="shown.length > 0" class="row-actions">
    <Button
      v-for="item in shown"
      :key="item.key"
      :danger="item.danger"
      size="small"
      type="link"
      @click="emit('choose', item.key)"
    >
      {{ item.label }}
    </Button>
    <Dropdown v-if="rest.length > 0" :trigger="['click']">
      <Button
        :aria-label="say('more', { name: name || say('thisRow') })"
        class="row-actions-more"
        size="small"
        type="text"
      >
        <OsIcon name="more" small />
      </Button>
      <template #overlay>
        <Menu @click="emit('choose', String($event.key))">
          <MenuItem v-for="item in rest" :key="item.key" :danger="item.danger">
            {{ item.label }}
          </MenuItem>
        </Menu>
      </template>
    </Dropdown>
  </div>
</template>
<style scoped>
.row-actions {
  display: inline-flex;
  flex-wrap: wrap;
  gap: var(--os-s1);
  align-items: center;
}

/* 图标按钮在手机上也要够大。 */
.row-actions-more {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: var(--os-ctl-s);
}
</style>
