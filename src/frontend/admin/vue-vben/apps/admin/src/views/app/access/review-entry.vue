<script setup lang="ts">
// 目录页工具栏的待核入口。是否显示只看服务端是否允许读取清单，不按前端菜单推断。
import {
  nextTick,
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  onMounted,
  ref,
} from 'vue';

import { Button } from 'ant-design-vue';

import { confirmedEpoch } from './epoch';

/** 入口用到的会话内容。 */
export interface EntrySession {
  clear: () => void; // 清掉内容，作废在途请求
  count: () => Promise<void>; // 只问数量
  handled: boolean; // 本次打开后办结过
  start: () => Promise<boolean>; // 从头读取清单
  total: number; // 待核数量
  visible: boolean; // 服务端允许查看
}

const props = defineProps<{
  label: string; // 按钮文字
  name: string; // 测试标识的前缀
  session: EntrySession; // 入口和抽屉共用
}>();
const emit = defineEmits<{ saved: [] }>();
const opened = ref(false);
const trigger = ref<InstanceType<typeof Button>>();

// 每次打开都重新读取，不沿用入口计数时的清单。
function open() {
  opened.value = true;
  void props.session.start();
}

// 关闭后作废在途请求。办结过申请时通知目录页回读。
function close() {
  const { session } = props;
  opened.value = false;
  session.clear();
  if (session.handled) emit('saved');
  session.handled = false;
  void nextTick(() => (trigger.value?.$el as HTMLElement | null)?.focus?.());
}

// 清单打开期间由清单自己更新数量，不在背后重读。
function count() {
  return opened.value ? undefined : props.session.count();
}
defineExpose({ count, open });

// 刚登录时，顶部可能还在核实选了哪个账套。核实以前先等，免得入口要刷新才出现。
let waiting = 0;
function rest() {
  window.clearInterval(waiting);
}
function arrive() {
  rest();
  if (confirmedEpoch()) return void props.session.count();
  waiting = window.setInterval(() => {
    if (confirmedEpoch()) arrive();
  }, 150);
}

// 首次进入和重新激活各计数一次，离开页面时清掉内容。
let activated = false;
onMounted(arrive);
onActivated(() => {
  if (activated) arrive();
  activated = true;
});
onDeactivated(() => {
  rest();
  opened.value = false;
  props.session.clear();
});
onBeforeUnmount(() => {
  rest();
  props.session.clear();
});
</script>
<template>
  <!-- 服务端不允许查看时什么都不显示。 -->
  <Button
    v-if="session.visible"
    ref="trigger"
    :data-testid="`${name}-open`"
    @click="open"
  >
    {{ label }}{{ session.total > 0 ? ` ${session.total}` : '' }}
  </Button>
  <slot v-if="opened" :close="close"></slot>
</template>
