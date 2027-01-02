<script setup lang="ts">
// 申请清单：电脑和手机都是两三行一条，每行一个动作。
import type { WorkItem } from '#/api/composables/enterprise-workflow';

import { useI18n } from '@vben/locales';

import { Button } from 'ant-design-vue';

import { OsList, OsRow, OsState, OsStatus } from '#/components/os';

import { messages } from './messages';
import { stateKind } from './presentation';

defineProps<{
  busy?: boolean; // 正在读取时不能打开
  page: number; // 当前页
  rows: readonly WorkItem[]; // 已获权的申请
  total: number; // 服务端总数
}>();
defineEmits<{ open: [row: WorkItem]; turn: [page: number] }>();
const { t } = useI18n({ messages, useScope: 'local' });
</script>
<template>
  <OsList v-if="rows.length > 0" :label="t('desk')">
    <OsRow v-for="row in rows" :key="row.caseId">
      {{ row.title }}
      <template #meta>
        <span>{{ t(row.business || 'business') }} · #{{ row.caseId }}</span>
        <span>{{ t('effective') }} {{ row.effectiveOn || t('none') }}</span>
        <span>{{ t('version') }} {{ row.revision }}</span>
        <OsStatus :kind="stateKind(row.state)">
          {{ t(row.state || 'state') }}
        </OsStatus>
        <OsStatus v-if="row.execution" :kind="stateKind(row.execution)">
          {{ t(row.execution) }}
        </OsStatus>
        <OsStatus v-if="row.issue" kind="bad">{{ t(row.issue) }}</OsStatus>
      </template>
      <template #action>
        <Button
          :aria-label="`${t('more')} ${row.title}`"
          :data-testid="`work-open-${row.caseId}`"
          :disabled="busy"
          size="small"
          type="link"
          @click="$emit('open', row)"
        >
          {{ t('more') }}
        </Button>
      </template>
    </OsRow>
  </OsList>
  <OsState v-else kind="empty" :title="t('empty')" />
  <!-- 服务端每页十条，只有一页时不显示翻页。 -->
  <footer v-if="total > 10" class="work-pager">
    <span>{{ total }} {{ t('of') }}</span>
    <Button :disabled="page <= 1 || busy" @click="$emit('turn', page - 1)">
      {{ t('previous') }}
    </Button>
    <span>{{ page }}</span>
    <Button
      :disabled="page * 10 >= total || busy"
      @click="$emit('turn', page + 1)"
    >
      {{ t('next') }}
    </Button>
  </footer>
</template>
<style scoped>
.work-pager {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  align-items: center;
  justify-content: flex-end;
  margin-top: var(--os-s3);
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}
</style>
