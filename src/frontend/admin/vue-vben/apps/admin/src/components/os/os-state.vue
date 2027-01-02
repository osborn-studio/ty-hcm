<script setup lang="ts">
// 空白、读取中、读取失败、没有权限。四种说法不同，都不显示成 0。
import { onBeforeUnmount, ref, watch } from 'vue';

import { $t } from '@vben/locales';

import { Button } from 'ant-design-vue';

import OsIcon from './os-icon.vue';

const props = defineProps<{
  /** 哪一种情况。 */
  kind: 'denied' | 'empty' | 'failed' | 'loading';
  /** 空白时写现在的情况，失败时写没读到什么。 */
  title?: string;
}>();
defineEmits<{ retry: [] }>();

// 超过 5 秒说明比平时慢，让人知道没有卡死。
const slow = ref(false);
let timer: ReturnType<typeof setTimeout> | undefined;
watch(
  () => props.kind,
  (kind) => {
    clearTimeout(timer);
    slow.value = false;
    if (kind === 'loading') timer = setTimeout(() => (slow.value = true), 5000);
  },
  { immediate: true },
);
onBeforeUnmount(() => clearTimeout(timer));
</script>
<template>
  <div v-if="kind === 'loading'" aria-busy="true" class="os-state-loading">
    <p role="status">{{ $t(slow ? 'os.state.slow' : 'os.state.loading') }}</p>
    <i aria-hidden="true"></i><i aria-hidden="true"></i>
    <i aria-hidden="true"></i>
  </div>
  <div
    v-else
    class="os-state"
    :class="`os-state-${kind}`"
    :role="kind === 'failed' ? 'alert' : undefined"
  >
    <strong v-if="kind === 'failed'">
      <OsIcon name="bad" small />
      {{ $t('os.state.failed', { name: title || $t('os.state.page') }) }}
    </strong>
    <strong v-else-if="kind === 'denied'">
      <OsIcon name="lock" small />{{ title || $t('os.state.denied') }}
    </strong>
    <strong v-else>{{ title || $t('os.none') }}</strong>
    <p v-if="kind === 'failed'">{{ $t('os.state.failedHint') }}</p>
    <p v-if="kind === 'denied'">{{ $t('os.state.deniedHint') }}</p>
    <slot></slot>
    <Button v-if="kind === 'failed'" class="mt-3" @click="$emit('retry')">
      {{ $t('os.retry') }}
    </Button>
  </div>
</template>
<style scoped>
/* 虚线框只表示这里空着。 */
.os-state {
  padding: var(--os-s5);
  color: var(--os-ink-2);
  border: var(--os-bw) dashed var(--os-line-control);
  border-radius: var(--os-r-md);
}

.os-state strong {
  display: flex;
  gap: var(--os-s1);
  align-items: center;
  font-weight: var(--os-w-bold);
  color: var(--os-ink);
}

.os-state-failed strong {
  color: var(--os-bad);
}

.os-state p {
  margin: 2px 0 0;
}

.os-state-loading p {
  margin: 0 0 var(--os-s3);
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

/* 三条长短不一的轮廓，代表还没到的内容。 */
.os-state-loading i {
  display: block;
  width: 72%;
  height: 14px;
  margin-bottom: var(--os-s3);
  background: var(--os-hover);
  border-radius: var(--os-r-sm);
}

.os-state-loading i:nth-of-type(1) {
  width: 38%;
}

.os-state-loading i:nth-of-type(3) {
  width: 54%;
}
</style>
