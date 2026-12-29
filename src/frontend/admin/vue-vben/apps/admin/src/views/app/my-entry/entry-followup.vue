<script setup lang="ts">
// 提交后对照表只解释本人会看到的公开步骤。
import { $t } from '@vben/locales';

import { PersonnelTag } from '#/views/app/personnel/shared';

import { entryLabel } from './shared/labels';

// 每行依次为进度、本人看到的说明及本人动作。
const steps = [
  ['VERIFY', 'verifyPrompt', 'waitVerify'],
  ['PENDING', 'approvePrompt', 'wait'],
  ['RETURNED', 'returnedPrompt', 'wait'],
  ['ARRIVAL', 'arrivePrompt', 'report'],
  ['ENTERED', 'joinedPrompt', 'none'],
  ['CANCELLED', 'cancelledPrompt', 'cancelled'],
] as const;
</script>

<template>
  <a-card :title="$t('myEntry.later')" :bordered="false">
    <table class="tasks">
      <thead>
        <tr>
          <th>{{ $t('myEntry.status') }}</th>
          <th>{{ $t('myEntry.what') }}</th>
          <th>{{ $t('myEntry.progressNote') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="[stage, description, action] in steps" :key="stage">
          <td><PersonnelTag :value="stage" /></td>
          <td>{{ entryLabel(description) }}</td>
          <td>{{ entryLabel(action) }}</td>
        </tr>
      </tbody>
    </table>
  </a-card>
</template>
