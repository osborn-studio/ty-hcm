<script setup lang="ts">
// 手机上的员工清单：一人两三行，不横向滚动，内容与表格同一份名单。
import type { DailyRow } from './roster-daily';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { OsList, OsRow, OsStatus } from '#/components/os';

import { screenValue, visibleActions } from './roster-daily';
import { progressMark, statusMark } from './roster-mark';
import RosterPerson from './roster-person.vue';

const props = defineProps<{
  /** 当前页码。 */
  page: number;
  /** 总页数。 */
  pages: number;
  /** 这一页的员工。 */
  rows: DailyRow[];
  /** 当前分段。 */
  tab: string;
}>();
defineEmits<{ open: [row: DailyRow, action: string]; turn: [page: number] }>();
const t = (key: string) => $t(`personnelRoster.${key}`); // 与表头用同一份名称

// 第二行放能认出人的几项，没有权限的那项后端不返回，这里不占位。
const places = ['staffNo', 'company', 'store', 'position', 'relation'];
// 日期单独一行并写明是什么日期。
const dates = ['date', 'lastDay', 'exitReason'];

// 只列这一行真正有的内容。
function values(row: DailyRow, fields: string[]) {
  return fields
    .map((field) => ({
      field,
      value: screenValue(row, field, $t('personnel.unset')),
    }))
    .filter((item) => item.value);
}

// 待入职写预计入职，其余写入职日期。
function title(field: string) {
  return t(field === 'date' && props.tab === 'PENDING' ? 'expected' : field);
}

// 员工状态和办理进度分开写，两个都可能没有。待入职分段里人人相同，不重复写状态。
function marks(row: DailyRow) {
  const status =
    props.tab === 'PENDING'
      ? undefined
      : statusMark(row.names?.status || row.fields?.status);
  return [status, progressMark(row.progress)].filter(
    (mark) => mark !== undefined,
  );
}

// 每条清单要显示的全部内容。
const items = computed(() =>
  props.rows.map((row) => ({
    actions: visibleActions(row, props.tab).filter((key) => key !== 'detail'),
    dates: values(row, dates),
    marks: marks(row),
    places: values(row, places),
    row,
  })),
);
</script>

<template>
  <OsList :label="$t('osRoster.list')">
    <OsRow v-for="(item, i) in items" :key="item.row.key ?? i">
      <RosterPerson
        :row="item.row"
        :tab="tab"
        @open="$emit('open', item.row, 'detail')"
      />
      <template #meta>
        <OsStatus v-for="mark in item.marks" :key="mark.text" :kind="mark.kind">
          {{ mark.text }}
        </OsStatus>
        <span v-for="place in item.places" :key="place.field">
          {{ place.value }}
        </span>
        <span v-for="date in item.dates" :key="date.field">
          {{ title(date.field) }} {{ date.value }}
        </span>
      </template>
      <template v-if="item.actions.length > 0" #action>
        <a-button
          v-for="action in item.actions"
          :key="action"
          @click="$emit('open', item.row, action)"
        >
          {{ t(action) }}
        </a-button>
      </template>
    </OsRow>
  </OsList>
  <!-- 只有一页时不放翻页。 -->
  <nav v-if="pages > 1" :aria-label="$t('osRoster.list')" class="turns">
    <a-button :disabled="page <= 1" @click="$emit('turn', page - 1)">
      {{ $t('osRoster.previous') }}
    </a-button>
    <span role="status">{{ $t('osRoster.page', { page, pages }) }}</span>
    <a-button
      data-next
      :disabled="page >= pages"
      @click="$emit('turn', page + 1)"
    >
      {{ $t('osRoster.next') }}
    </a-button>
  </nav>
</template>

<style scoped>
.turns {
  display: flex;
  gap: var(--os-s3);
  align-items: center;
  justify-content: space-between;
  padding-top: var(--os-s3);
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}
</style>
