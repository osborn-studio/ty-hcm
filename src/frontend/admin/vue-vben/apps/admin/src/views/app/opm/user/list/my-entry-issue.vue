<script setup lang="ts">
// 用户管理编辑现有账号时当面发放，回查不回显凭据。
import { onScopeDispose, ref } from 'vue';

import { $t } from '@vben/locales';
import { formatDate } from '@vben/utils';

import { Modal as AModal } from 'ant-design-vue';

import { OsNotice } from '#/components/os';
import {
  activationState,
  useActivation,
} from '#/views/_core/authentication/my-entry-activation';

const props = defineProps<{ userId: number }>(); // 当前抽屉中的平台账号
const { ticket, result, issue, read, clear, failure, busy, pending } =
  useActivation();
const open = ref(false); // 凭据与结果共用显示窗口

// 只在当面发放得到首次回执时才展示凭据。
async function show(issuance: boolean) {
  open.value = true;
  await (issuance ? issue(props.userId) : read(props.userId));
}

/** 有效期和激活时间写到分。 */
function minute(time?: string) {
  return formatDate(time ?? '', 'YYYY-MM-DD HH:mm');
}

// 关闭后不保留凭据。
function close() {
  clear();
  open.value = false;
}
onScopeDispose(close);
</script>

<template>
  <div class="entry-query">
    <a-button :disabled="busy" @click="show(false)">
      {{ $t('myEntry.queryActivation') }}
    </a-button>
  </div>
  <!-- 凭据绝不放进弹窗标题、通知或日志。 -->
  <AModal
    :open="open"
    :title="$t('myEntry.activationTitle')"
    :footer="null"
    :closable="!busy"
    :mask-closable="false"
    @cancel="close"
  >
    <p v-if="busy">{{ $t('personnel.loading') }}</p>
    <OsNotice v-if="failure" kind="bad">{{ failure }}</OsNotice>
    <template v-if="ticket">
      <p>{{ $t('myEntry.give') }}</p>
      <p>{{ $t('myEntry.issueNo') }} · {{ ticket.issueNo }}</p>
      <p class="entry-token">
        {{ $t('myEntry.credential') }} · {{ ticket.token }}
      </p>
      <p>{{ $t('myEntry.expires') }} · {{ minute(ticket.expiresAt) }}</p>
    </template>
    <template v-if="result">
      <p>
        {{ $t('myEntry.activationResult') }} ·
        {{ $t(`myEntry.${activationState(result)}`) }}
      </p>
      <p v-if="result.issueNo">
        {{ $t('myEntry.issueNo') }} · {{ result.issueNo }}
      </p>
      <p v-if="result.usedAt">
        {{ $t('myEntry.used') }} · {{ minute(result.usedAt) }}
      </p>
      <p v-else-if="result.expiresAt">
        {{ $t('myEntry.expires') }} · {{ minute(result.expiresAt) }}
      </p>
      <!-- 待激活账号才可现场发放，重发前说明旧票会失效。 -->
      <a-popconfirm
        v-if="result.status === 'PENDING' && !result.usedAt && !pending"
        :title="$t('myEntry.issueHelp')"
        :ok-text="$t('myEntry.issueConfirm')"
        :cancel-text="$t('myEntry.cancel')"
        @confirm="show(true)"
      >
        <a-button type="primary" :disabled="busy" class="entry-issue">
          {{ $t('myEntry.issue') }}
        </a-button>
      </a-popconfirm>
    </template>
    <a-button v-if="pending" :disabled="busy" @click="show(false)">
      {{ $t('myEntry.query') }}
    </a-button>
    <a-button :disabled="busy" @click="close">
      {{ $t('myEntry.close') }}
    </a-button>
  </AModal>
</template>
<style scoped>
.entry-query {
  margin-bottom: var(--os-s4);
}

/* 凭据很长，可以在任意位置换行。 */
.entry-token {
  word-break: break-all;
}

.entry-issue {
  margin-right: var(--os-s2);
}
</style>
