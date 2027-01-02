<script setup lang="ts">
// 两人同时修改：只列不一样的字段，由当事人选一版，不自动覆盖。
import { computed } from 'vue';

import { $t } from '@vben/locales';

import { Button, Modal } from 'ant-design-vue';

/** 一个字段的两个版本。 */
export interface OsConflictRow {
  /** 字段名称。 */
  label: string;
  /** 本人的值。 */
  mine?: string;
  /** 对方的值。 */
  theirs?: string;
}

const props = defineProps<{
  /** 对方是谁。 */
  by: string;
  /** 是否打开。 */
  open: boolean;
  /** 两边的全部字段。 */
  rows: readonly OsConflictRow[];
}>();
defineEmits<{ later: []; mine: []; theirs: [] }>();

const differences = computed(() =>
  props.rows.filter((row) => (row.theirs ?? '') !== (row.mine ?? '')),
);
</script>
<template>
  <Modal
    :open="open"
    :title="$t('os.conflict.title', { name: by })"
    :width="560"
    @cancel="$emit('later')"
  >
    <p class="os-conflict-hint">{{ $t('os.conflict.hint', { name: by }) }}</p>
    <div class="os-conflict">
      <section>
        <h3>{{ $t('os.conflict.theirs', { name: by }) }}</h3>
        <dl v-for="row in differences" :key="row.label">
          <dt>{{ row.label }}</dt>
          <dd>{{ row.theirs || $t('os.none') }}</dd>
        </dl>
      </section>
      <section>
        <h3>{{ $t('os.conflict.mine') }}</h3>
        <dl v-for="row in differences" :key="row.label">
          <dt>{{ row.label }}</dt>
          <dd>{{ row.mine || $t('os.none') }}</dd>
        </dl>
      </section>
    </div>
    <template #footer>
      <div class="os-conflict-actions">
        <Button data-testid="conflict-later" @click="$emit('later')">
          {{ $t('os.conflict.later') }}
        </Button>
        <Button data-testid="conflict-theirs" @click="$emit('theirs')">
          {{ $t('os.conflict.keepTheirs', { name: by }) }}
        </Button>
        <Button
          data-testid="conflict-mine"
          type="primary"
          @click="$emit('mine')"
        >
          {{ $t('os.conflict.keepMine') }}
        </Button>
      </div>
    </template>
  </Modal>
</template>
<style scoped>
.os-conflict-hint {
  color: var(--os-ink-2);
}

.os-conflict {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: var(--os-s3);
  margin-top: var(--os-s4);

  @media (width <= 760px) {
    grid-template-columns: 1fr;
  }
}

.os-conflict section {
  min-width: 0;
  padding: var(--os-s3);
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);
}

.os-conflict h3 {
  margin: 0;
  font-size: var(--os-t-md);
  font-weight: var(--os-w-bold);
}

.os-conflict dl {
  margin: var(--os-s2) 0 0;
}

.os-conflict dt {
  font-size: var(--os-t-xs);
  color: var(--os-ink-2);
}

.os-conflict dd {
  margin: 0;
  font-weight: var(--os-w-bold);
  overflow-wrap: anywhere;
}

/* 三个按钮放不下时换行，不挤出弹窗。 */
.os-conflict-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;

  @media (width <= 760px) {
    flex-direction: column-reverse;
  }
}

/* 组件库给弹窗底部的按钮加了左边距，这里统一用间距。 */
.os-conflict-actions :deep(.ant-btn) {
  margin: 0 !important;
}
</style>
