<script setup lang="ts">
// 有稿关闭的统一确认层，继续编辑始终是默认安全动作。
import { nextTick, ref, watch } from 'vue';

import { trapFocus } from './drawer-layer';

const props = defineProps<{ open: boolean; unknown?: boolean }>();
const emit = defineEmits<{ continue: []; discard: [] }>();
const panel = ref<HTMLElement>();
const continuing = ref<HTMLButtonElement>();

// 每次打开都把焦点放在继续编辑，避免误丢弃。
watch(
  () => props.open,
  async (open) => {
    if (!open) return;
    await nextTick();
    continuing.value?.focus();
  },
  { immediate: true },
);

// Esc 等同继续，Tab 只在确认层循环。
function keydown(event: KeyboardEvent) {
  if (event.key === 'Escape') {
    event.preventDefault();
    event.stopPropagation();
    emit('continue');
  }
  if (event.key === 'Tab' && panel.value) trapFocus(event, panel.value);
}
</script>

<template>
  <div
    v-if="open"
    ref="panel"
    class="bg-background/80 absolute inset-0 z-50 flex items-center justify-center p-6"
    data-testid="drawer-discard"
    role="alertdialog"
    aria-modal="true"
    aria-labelledby="drawer-discard-title"
    @keydown="keydown"
  >
    <section class="bg-card w-full max-w-sm rounded-lg border p-5 shadow-lg">
      <h2 id="drawer-discard-title" class="mb-2 text-base font-semibold">
        {{ unknown ? '办理结果尚未确认' : '保留未提交的更改？' }}
      </h2>
      <p v-if="unknown" class="text-muted-foreground mb-5 text-sm">
        请求已发出。关闭不会撤销办理，请核对结果后再操作。
      </p>
      <p v-else class="text-muted-foreground mb-5 text-sm">
        继续编辑会保留当前输入和校验状态，放弃更改才会清空草稿。
      </p>
      <div class="flex justify-end gap-2">
        <button
          ref="continuing"
          class="rounded-md border px-4 py-2"
          data-testid="drawer-continue"
          type="button"
          @click="emit('continue')"
        >
          继续编辑
        </button>
        <button
          class="rounded-md border border-red-500 px-4 py-2 text-red-600"
          data-testid="drawer-discard-confirm"
          type="button"
          @click="emit('discard')"
        >
          {{ unknown ? '关闭并稍后核对' : '放弃更改' }}
        </button>
      </div>
    </section>
  </div>
</template>
