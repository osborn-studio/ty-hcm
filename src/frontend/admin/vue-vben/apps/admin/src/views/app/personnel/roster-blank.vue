<script setup lang="ts">
// 名单空着时说明原因：没有符合条件的、没读到、名单有更新、没有权限，各有下一步。
import { $t } from '@vben/locales';

import { OsState } from '#/components/os';

defineProps<{
  /** 空串表示读到了但没有符合条件的员工。 */
  failure: '' | 'changed' | 'denied' | 'failed';
}>();
defineEmits<{ reset: []; retry: [] }>();
</script>

<template>
  <OsState
    v-if="failure === 'failed'"
    kind="failed"
    :title="$t('personnelRoster.title')"
    @retry="$emit('retry')"
  />
  <OsState v-else-if="failure === 'denied'" kind="denied" />
  <!-- 别人改过名单，旧的那份不能接着翻，重新读一次就好。 -->
  <OsState
    v-else-if="failure === 'changed'"
    kind="empty"
    :title="$t('osRoster.changed')"
  >
    <p role="alert">{{ $t('osRoster.changedHint') }}</p>
    <a-button class="mt-3" @click="$emit('retry')">
      {{ $t('osRoster.reload') }}
    </a-button>
  </OsState>
  <OsState v-else kind="empty" :title="$t('personnelRoster.empty')">
    <p>{{ $t('personnelRoster.emptyHelp') }}</p>
    <a-button class="mt-3" @click="$emit('reset')">
      {{ $t('personnel.reset') }}
    </a-button>
  </OsState>
</template>
