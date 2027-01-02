<script setup lang="ts">
// 有稿关闭的统一确认层，继续编辑始终是默认安全动作。
import { nextTick, ref, watch } from 'vue';

import { Button } from 'ant-design-vue';

import { trapFocus } from './drawer-layer';
import { useWords } from './words';

const props = defineProps<{ open: boolean; unknown?: boolean }>();
const emit = defineEmits<{ continue: []; discard: [] }>();
const panel = ref<HTMLElement>();
const continuing = ref<InstanceType<typeof Button>>();
const w = useWords();

// 每次打开都把焦点放在继续编辑，避免误丢弃。
watch(
  () => props.open,
  async (open) => {
    if (!open) return;
    await nextTick();
    (continuing.value?.$el as HTMLElement | undefined)?.focus();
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
    class="drawer-discard"
    data-testid="drawer-discard"
    role="alertdialog"
    aria-modal="true"
    aria-labelledby="drawer-discard-title"
    aria-describedby="drawer-discard-text"
    @keydown="keydown"
  >
    <!-- 结果还没确认时换一种说法，不说成放弃。 -->
    <section>
      <h2 id="drawer-discard-title">
        {{ w(unknown ? 'discard.unknownTitle' : 'discard.title') }}
      </h2>
      <p id="drawer-discard-text">
        {{ w(unknown ? 'discard.unknownText' : 'discard.text') }}
      </p>
      <!-- 主按钮和默认焦点都给继续编辑，免得误丢内容。 -->
      <footer>
        <Button
          ref="continuing"
          data-testid="drawer-continue"
          type="primary"
          @click="emit('continue')"
        >
          {{ w('discard.stay') }}
        </Button>
        <Button data-testid="drawer-discard-confirm" @click="emit('discard')">
          {{ w(unknown ? 'discard.leaveUnknown' : 'discard.leave') }}
        </Button>
      </footer>
    </section>
  </div>
</template>
<style scoped>
/* 盖住整个侧栏内容，下面的表单暂时点不到。 */
.drawer-discard {
  position: absolute;
  inset: 0;
  z-index: 50;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--os-s4);
  background: var(--os-scrim);
  border-radius: var(--os-r-md);
}

/* 确认框本身，宽度按统一的对话框。 */
.drawer-discard section {
  width: 100%;
  max-width: var(--os-dialog);
  padding: 20px;
  background: var(--os-surface);
  border-radius: var(--os-r-lg);
  box-shadow: var(--os-shadow);
}

.drawer-discard h2 {
  margin: 0 0 var(--os-s2);
  font-size: var(--os-t-lg);
  font-weight: var(--os-w-bold);
  line-height: var(--os-lh-tight);
}

.drawer-discard p {
  margin: 0 0 var(--os-s5);
  color: var(--os-ink-2);
}

.drawer-discard footer {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
}
</style>
