<script setup lang="ts">
// 退回时仍通过的项目列在独立只读区，不复用输入控件。
import { $t } from '@vben/locales';

import { entryLabel } from './shared/labels';

defineProps<{ rows: { key: string; value: string }[] }>(); // 未受影响的已核资料
</script>

<template>
  <a-card
    v-if="rows.length > 0"
    :bordered="false"
    :title="$t('myEntry.unchanged')"
  >
    <table class="tasks">
      <thead>
        <tr>
          <th>{{ $t('myEntry.item') }}</th>
          <th>{{ $t('myEntry.details') }}</th>
          <th>{{ $t('myEntry.result') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="row in rows" :key="row.key">
          <td>{{ entryLabel(row.key) }}</td>
          <td class="break-all">{{ row.value }}</td>
          <td>
            <a-tag color="green">{{ $t('myEntry.reviewed') }}</a-tag>
          </td>
        </tr>
      </tbody>
    </table>
  </a-card>
</template>
