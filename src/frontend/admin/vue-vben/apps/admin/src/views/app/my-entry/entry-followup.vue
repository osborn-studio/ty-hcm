<script setup lang="ts">
// 提交后只解释本人会看到的公开步骤。现在这一步已经写在标题里，不再重复。
import { $t } from '@vben/locales';

import { personnelLabel } from '#/api';
import { OsCard, OsList, OsRow } from '#/components/os';

import { entryLabel } from './shared/labels';

// 每行依次为进度、本人看到的说明及本人动作。
const steps = [
  ['PENDING', 'approvePrompt', 'wait'],
  ['RETURNED', 'returnedPrompt', 'wait'],
  ['ARRIVAL', 'arrivePrompt', 'report'],
  ['ENTERED', 'joinedPrompt', 'none'],
  ['CANCELLED', 'cancelledPrompt', 'cancelled'],
] as const;
</script>

<template>
  <OsCard :title="$t('myEntry.later')">
    <!-- 每一步写会看到什么、要做什么。 -->
    <OsList :label="$t('myEntry.later')">
      <OsRow v-for="[stage, description, action] in steps" :key="stage">
        {{ personnelLabel('progress', stage) }}
        <template #meta>
          <p class="entry-followup-note">{{ entryLabel(description) }}</p>
          <p class="entry-followup-note">
            {{ $t('myEntry.progressNote') }} · {{ entryLabel(action) }}
          </p>
        </template>
      </OsRow>
    </OsList>
  </OsCard>
</template>

<style scoped>
.entry-followup-note {
  width: 100%;
  margin: 0;
}
</style>
