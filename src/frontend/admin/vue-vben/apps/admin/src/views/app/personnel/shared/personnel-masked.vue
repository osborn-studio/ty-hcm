<script setup lang="ts">
// 证件号、银行卡号和工资默认遮住，点「查看」先留记录再显示这一项。
import type { MaskedGuard } from './masked-value';

import { computed, watch } from 'vue';

import { $t } from '@vben/locales';

import { maskedText, maskedValue } from './masked-value';

const props = defineProps<{
  format?: (value: string) => string; // 完整内容的显示格式
  guard?: MaskedGuard; // 页面没有自己核对权限时传入
  label: string; // 资料名称，供读屏区分按钮
  read?: () => Promise<string>; // 不传时只显示遮住的样子
  subject?: string; // 当前员工或单据，变化时重新遮住
  tail?: string; // 后四位，工资和过短的号码没有
}>();
const viewer = maskedValue({
  guard: () => props.guard,
  read: async () => (await props.read?.()) ?? '',
});
const { busy, failure, value } = viewer;
const shown = computed(() => {
  if (!value.value) return maskedText(props.tail);
  return props.format?.(value.value) ?? value.value;
});
const action = computed(() =>
  $t(value.value ? 'personnel.hide' : 'personnel.view'),
);

// 显示后同一个按钮用来重新遮住，键盘焦点不会丢。
function toggle() {
  if (value.value) viewer.clear();
  else void viewer.open();
}
// 同步清掉，换人后的画面不会带出上一个人的内容。
watch(
  () => [props.subject, props.label, props.tail],
  () => viewer.clear(),
  { flush: 'sync' },
);
</script>

<template>
  <!-- 提示单独占一行。外层不设成块，出错时号码、按钮和左边的名称都不挪位置。 -->
  <span>
    <span class="inline-flex max-w-full flex-wrap items-center gap-x-2">
      <span class="min-w-0 break-all">{{ shown }}</span>
      <slot></slot>
      <!-- 手机上按钮不小于 44px，电脑上保持一行的高度。 -->
      <a-button
        v-if="read"
        type="link"
        class="px-1 max-md:min-h-11 max-md:min-w-11"
        :aria-label="`${action} ${label}`"
        :loading="busy"
        @click="toggle"
      >
        {{ action }}
      </a-button>
    </span>
    <span v-if="failure" role="alert" class="text-destructive block">
      {{ $t(`personnel.${failure}`) }}
    </span>
  </span>
</template>
