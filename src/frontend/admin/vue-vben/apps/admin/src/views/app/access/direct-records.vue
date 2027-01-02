<script setup lang="ts">
// 个人授权记录。还有效的全部露出来，已经结束的收在下面，点开再看。
import type {
  AccessPanel,
  DirectRecord as DirectRow,
} from '#/api/composables/enterprise-access';

import { computed } from 'vue';

import { $t, useI18n } from '@vben/locales';

import { OsList, OsState } from '#/components/os';

import DirectRecord from './direct-record.vue';
import { messages } from './messages';

const props = defineProps<{
  /** 现在不能点撤销，例如正在提交。 */
  disabled?: boolean;
  panel: AccessPanel;
  /** 现在能不能开始撤销，由办理表单决定。 */
  writable?: boolean;
}>();
const emit = defineEmits<{ revoke: [entry: DirectRow] }>();
const { t } = useI18n({ messages, useScope: 'local' });

// 按后端给的状态分两段，状态认不出来时留在上面。
const over = new Set(['EXPIRED', 'INVALID', 'REVOKED']);
const ended = computed(() =>
  (props.panel.direct ?? []).filter((row) => over.has(row.status ?? '')),
);
const live = computed(() =>
  (props.panel.direct ?? []).filter((row) => !over.has(row.status ?? '')),
);
</script>
<template>
  <OsState v-if="!panel.direct?.length" :title="t('noRows')" kind="empty" />
  <OsList v-if="live.length > 0" :label="t('record')">
    <DirectRecord
      v-for="entry in live"
      :key="entry.id"
      :disabled="disabled"
      :entry="entry"
      :time-zone="panel.timeZone"
      :writable="writable"
      @revoke="emit('revoke', entry)"
    />
  </OsList>
  <details
    v-if="ended.length > 0"
    class="access-more"
    data-testid="direct-ended"
  >
    <summary>
      {{ $t('osAccess.access.ended', { count: ended.length }) }}
    </summary>
    <OsList :label="$t('osAccess.access.ended', { count: ended.length })">
      <DirectRecord
        v-for="entry in ended"
        :key="entry.id"
        :entry="entry"
        :time-zone="panel.timeZone"
      />
    </OsList>
  </details>
</template>
<style scoped src="./access.css"></style>
