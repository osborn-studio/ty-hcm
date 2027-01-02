<script setup lang="ts">
// 退回时仍通过的项目列在独立只读区，不复用输入控件。
import { $t } from '@vben/locales';

import { OsCard, OsList, OsRow, OsStatus } from '#/components/os';

import { entryLabel } from './shared/labels';

defineProps<{ rows: { key: string; value: string }[] }>(); // 未受影响的已核资料
</script>

<template>
  <OsCard
    v-if="rows.length > 0"
    :count="rows.length"
    :title="$t('myEntry.unchanged')"
  >
    <!-- 已通过的写内容和结果，不能改。 -->
    <OsList :label="$t('myEntry.unchanged')">
      <OsRow v-for="row in rows" :key="row.key">
        {{ entryLabel(row.key) }}
        <template #meta>{{ row.value }}</template>
        <template #action>
          <OsStatus kind="good">{{ $t('myEntry.reviewed') }}</OsStatus>
        </template>
      </OsRow>
    </OsList>
  </OsCard>
</template>
