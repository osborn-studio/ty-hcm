<script setup lang="ts">
// 清单里的人：头像字、姓名和几个文字标记，表格和手机清单共用。
import type { DailyRow } from './roster-daily';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { visibleActions } from './roster-daily';

const props = defineProps<{
  /** 名单里的一行。 */
  row: DailyRow;
  /** 当前分段。 */
  tab: string;
}>();
defineEmits<{ open: [] }>();

// 没有详情权限时姓名只是文字，不做成按钮。
const linked = computed(() =>
  visibleActions(props.row, props.tab).includes('detail'),
);
const initial = computed(() => [...(props.row.fields?.name ?? '')][0]);

// 支援门店、两家公司任职、重新入职中都是说明，不用颜色区分。
const notes = computed(() => [
  ...(props.row.supportNames ?? []).map((store) =>
    $t('personnelRoster.support', { store: store || $t('personnel.unset') }),
  ),
  ...(props.row.multiple ? [$t('personnelRoster.multiple')] : []),
  ...(props.row.reentering ? [$t('personnelRoster.reentering')] : []),
]);
</script>

<template>
  <span class="person">
    <span v-if="initial" aria-hidden="true" class="person-mark">
      {{ initial }}
    </span>
    <span class="person-text">
      <button
        v-if="linked"
        class="person-name"
        type="button"
        @click="$emit('open')"
      >
        {{ row.fields?.name }}
      </button>
      <span v-else class="person-name">{{ row.fields?.name }}</span>
      <span v-if="notes.length > 0" class="person-notes">
        <span
          v-for="(note, i) in notes"
          :key="i"
          class="person-note"
          :title="note"
        >
          {{ note }}
        </span>
      </span>
    </span>
  </span>
</template>

<style scoped>
.person {
  display: inline-flex;
  gap: var(--os-s2);
  align-items: center;
  max-width: 100%;
}

/* 表格一行高度固定，标记排在姓名下面；手机上地方够就排在同一行。 */
.person-text {
  display: grid;
  justify-items: start;
  min-width: 0;

  @media (width <= 760px) {
    display: flex;
    flex-wrap: wrap;
    gap: 2px var(--os-s2);
    align-items: center;
  }
}

.person-notes {
  display: flex;
  gap: var(--os-s1);
  max-width: 100%;
}

/* 头像字只作识别，读屏跳过。 */
.person-mark {
  display: grid;
  flex: none;
  place-items: center;
  width: 28px;
  height: 28px;
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-medium);
  color: var(--os-ink);
  background: var(--os-selected);
  border-radius: 50%;
}

.person-name {
  font-size: var(--os-t-md);
  font-weight: var(--os-w-bold);
  color: var(--os-ink);
  text-align: left;
  overflow-wrap: anywhere;
}

/* 姓名可点，平时和定稿一样是黑字，移上去出下划线。 */
button.person-name {
  min-height: 24px;

  @media (width <= 760px) {
    min-width: 44px;
    min-height: 44px;
  }

  &:hover {
    text-decoration: underline;
    text-underline-offset: 3px;
  }
}

.person-note {
  padding: 0 6px;
  overflow: hidden;
  font-size: var(--os-t-xs);
  line-height: 18px;
  color: var(--os-note);
  text-overflow: ellipsis;
  white-space: nowrap;
  background: var(--os-note-soft);
  border-radius: var(--os-r-sm);
}
</style>
