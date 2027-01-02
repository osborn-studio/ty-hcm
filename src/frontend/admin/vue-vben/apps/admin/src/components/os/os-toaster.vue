<script setup lang="ts">
// 提示条只放一处，由应用最外层挂载。手机上放在顶部，不盖住底部的下一步按钮。
import { $t } from '@vben/locales';

import OsIcon from './os-icon.vue';
import { closeToast, useToast } from './toast';

const { hold, release, toast } = useToast();

/** 先收起再撤回，撤回后的新提示不会被收掉。 */
function undo() {
  const run = toast.value?.undo;
  closeToast();
  run?.();
}
</script>
<template>
  <!-- 播报区一直在页面上，文字变化才会被读出。不用状态角色，免得和页面自己的状态撞名。 -->
  <div aria-live="polite" class="os-toaster">
    <div
      v-if="toast"
      class="os-toast"
      @focusin="hold"
      @focusout="release"
      @mouseenter="hold"
      @mouseleave="release"
    >
      <span>{{ toast.text }}</span>
      <button
        v-if="toast.undo"
        data-testid="toast-undo"
        type="button"
        @click="undo"
      >
        {{ $t('os.undo') }}
      </button>
      <button
        :aria-label="$t('os.close')"
        class="os-toast-close"
        type="button"
        @click="closeToast"
      >
        <OsIcon name="close" small />
      </button>
    </div>
  </div>
</template>
<style scoped>
.os-toast {
  position: fixed;
  bottom: 28px;
  left: 50%;
  z-index: 3000;
  display: flex;
  gap: var(--os-s3);
  align-items: center;
  max-width: calc(100vw - 24px);
  min-height: var(--os-ctl);
  padding: 6px var(--os-s2) 6px var(--os-s4);
  color: var(--os-on-toast);
  background: var(--os-toast);
  border-radius: var(--os-r-md);
  box-shadow: var(--os-shadow);
  transform: translateX(-50%);

  /* 手机上放到账套那一行下面，底部的按钮和账套都不挡。 */
  @media (width <= 760px) {
    top: calc(var(--os-bar) + var(--os-ctl) + var(--os-s2));
    bottom: auto;
    justify-content: space-between;
    width: calc(100vw - 24px);
  }
}

.os-toast button {
  display: grid;
  flex: none;
  place-items: center;
  min-width: var(--os-ctl-s);
  height: var(--os-ctl-s);
  padding: 0 var(--os-s3);
  font-weight: var(--os-w-medium);
  border: var(--os-bw) solid var(--os-toast-line);
  border-radius: var(--os-r-sm);
}

/* 深底上的焦点框用浅色。 */
.os-toast button:focus-visible {
  outline-color: var(--os-on-toast) !important;
}

.os-toast .os-toast-close {
  padding: 0;
  border-color: transparent;
}
</style>
