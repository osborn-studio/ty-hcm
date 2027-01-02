<script setup lang="ts">
// 待核授权、待核对应和提交对应共用的侧栏外框：标题、说明、重新读取和离开前的确认。
import { nextTick, ref } from 'vue';

import { Button, Drawer } from 'ant-design-vue';

import DrawerDiscard from '../directory/drawer-discard.vue';
import { useLeave } from '../directory/drawer-leave';
import { vGrantLayer } from './reason';

defineOptions({ name: 'ReviewDrawer' });
const props = defineProps<{
  busy: boolean; // 正在提交，不能关闭
  changed: boolean; // 有填过还没提交的内容
  name: string; // 测试标识的前缀
  note?: string; // 顶部说明，有说明才有重新读取
  reading?: boolean; // 正在读取
  refreshText?: string; // 重新读取的按钮文字
  title: string; // 标题
  unknown: boolean; // 提交后还没收到结果
}>();
const emit = defineEmits<{ close: []; refresh: [] }>();
const body = ref<HTMLElement>();

// 填过内容，或提交后还没收到结果时，离开前先问一次。
const { discard, leave, leaving, stay } = useLeave(
  () => props.unknown || props.changed,
);

// 提交期间不能关闭，避免看不到结果。
function close() {
  if (!props.busy) leave(() => emit('close'));
}

// 换了内容以后，焦点回到顶部，键盘和读屏从头开始。
async function top() {
  await nextTick();
  body.value?.focus();
}
defineExpose({ leave, top });
</script>
<template>
  <Drawer
    :open="true"
    width="min(600px, 100vw)"
    :body-style="{
      display: 'flex',
      flexDirection: 'column',
      overflow: 'hidden',
      padding: 0,
    }"
    :closable="!busy"
    :keyboard="!busy"
    :mask-closable="false"
    :title="title"
    root-class-name="access-panel"
    @close="close"
  >
    <!-- 内容区单独滚动，小屏也能看到完整内容和页脚。 -->
    <div v-grant-layer class="review-layer" :data-testid="`${name}-drawer`">
      <!-- 换步骤后焦点落在这里，读屏从头读起。 -->
      <div ref="body" class="review-body" tabindex="-1">
        <div v-if="note" class="review-head">
          <p class="access-hint">{{ note }}</p>
          <Button
            :data-testid="`${name}-refresh`"
            :disabled="busy || reading"
            @click="leave(() => emit('refresh'))"
          >
            {{ refreshText }}
          </Button>
        </div>
        <slot></slot>
      </div>
      <!-- 有没提交的内容时先问。 -->
      <DrawerDiscard
        :open="!!leaving"
        :unknown="unknown"
        @continue="stay"
        @discard="discard"
      />
    </div>
  </Drawer>
</template>
<style scoped src="./access.css"></style>
<style scoped>
/* 确认框盖住整个内容区，所以外层不滚动，只让里层滚动。 */
.review-layer {
  position: relative;
  display: flex;
  flex: 1;
  flex-direction: column;
  min-height: 0;
  line-height: var(--os-lh);
}

/* 每份申请之间留开，不用外边距。留白放在里层，离开前的询问才能盖满整块。 */
.review-body {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: var(--os-s4);
  min-height: 0;
  padding: var(--os-s5) var(--os-s5) 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  outline: none;
}

/* 内容多时整块滚动，各段自己不压缩。 */
.review-body :deep(> *) {
  flex: none;
}

/* 页脚要贴到底边，所以底部留白只加在没有页脚的最后一段。 */
.review-body :deep(> :last-child:not(:has(.access-actions))) {
  margin-bottom: var(--os-s5);
}

.review-head {
  display: flex;
  gap: var(--os-s3);
  align-items: flex-start;
  justify-content: space-between;
}

/* 说明长时换行，按钮保持原宽。 */
.review-head > button {
  flex: none;
}
</style>
