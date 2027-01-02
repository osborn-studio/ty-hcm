<script setup lang="ts">
// 撤销一台电脑的登录。本人只要确认，管理员还要填原因。
import type { hcmservicev1_AgentTokenItem as TokenItem } from '#/api/generated/hcm/admin/service/v1';
import type { AgentNotice } from '#/stores/agent/notice';

import { computed, ref, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import {
  Button as AButton,
  Modal as AModal,
  Input,
  notification,
} from 'ant-design-vue';

// 失败说明和重试编号，规则与短码允许页相同。
import { agentNotice } from '#/stores/agent/notice';
import { requestKeys } from '#/stores/agent/request-key';
import FeishuNotice from '#/views/_core/authentication/feishu-notice.vue';

import { deviceText } from './presentation';

const props = defineProps<{
  remove: (input: {
    id: string | undefined;
    reason?: string;
    requestKey: string;
  }) => Promise<void>; // 办理撤销，并更新页面上的清单
  withReason?: boolean; // 管理员撤销时必须填原因
}>();
const emit = defineEmits<{ reload: [] }>();
defineExpose({ ask });

const target = shallowRef<TokenItem>(); // 要撤销哪一台
const open = ref(false);
const reason = ref(''); // 撤销原因，进业务记录
const notice = ref<AgentNotice>(); // 没有撤销成功的说明
const busy = ref(false); // 正在提交，防止重复撤销
const { keyOf, renew } = requestKeys(); // 同样内容重试用同一个编号

// 清单已经变了，不能再用看到的这一条。
const stale = computed(() => notice.value?.reason === 'AGENT_TOKEN_NOT_FOUND');
const ready = computed(
  () => stale.value || !props.withReason || Boolean(reason.value.trim()),
);

/** 打开弹窗，每次都要重新填原因。 */
function ask(item: TokenItem) {
  target.value = item;
  reason.value = '';
  notice.value = undefined;
  open.value = true;
}

/** 关闭弹窗，不撤销。 */
function close() {
  open.value = false;
}

/** 提交撤销。没有成功时留在弹窗里，原因不丢。 */
async function submit() {
  const text = props.withReason ? { reason: reason.value.trim() } : {};
  const input = { id: target.value?.id, ...text };
  busy.value = true;
  notice.value = undefined;
  // 成功才关闭，失败时留着已填的原因。
  try {
    await props.remove({ ...input, requestKey: keyOf(input) });
    open.value = false;
    notification.success({
      description: $t('agent.revoke.doneText'),
      message: $t('agent.revoke.done'),
    });
  } catch (error) {
    notice.value = agentNotice(error);
    console.warn('[AI 工具] 没有撤销', notice.value.reason);
    // 编号和内容对不上，下次要换新的。
    if (notice.value.reason === 'AGENT_REQUEST_CONFLICT') renew();
  } finally {
    busy.value = false;
  }
}

/** 确认按钮：清单已经变了就重新读取，否则撤销。 */
function confirm() {
  if (busy.value || !ready.value) return;
  if (!stale.value) return submit();
  // 这条已经不在了，改为重新读取。
  open.value = false;
  emit('reload');
}
</script>

<template>
  <AModal
    v-model:open="open"
    :title="$t('agent.revoke.title')"
    :closable="!busy"
    :keyboard="!busy"
    :mask-closable="false"
  >
    <!-- 先写清是哪一台和后果。 -->
    <div class="revoke">
      <p class="revoke-name">
        <bdi>{{ deviceText(target?.deviceName) }}</bdi>
      </p>
      <p>{{ $t('agent.revoke.text') }}</p>
      <!-- 管理员撤销必须写原因。 -->
      <label v-if="withReason" class="revoke-reason">
        <span>{{ $t('agent.revoke.reason') }}</span>
        <Input.TextArea
          v-model:value="reason"
          :disabled="busy || stale"
          :maxlength="500"
          :placeholder="$t('agent.revoke.reasonTip')"
          :rows="3"
        />
      </label>
      <!-- 没有成功时写明原因和下一步。 -->
      <FeishuNotice :notice="notice" />
    </div>
    <!-- 清单已经变了时，确认按钮换成重新读取。 -->
    <template #footer>
      <AButton :disabled="busy" @click="close">
        {{ $t('agent.revoke.cancel') }}
      </AButton>
      <!-- 没填原因时不能点。 -->
      <AButton
        type="primary"
        :danger="!stale"
        :disabled="!ready"
        :loading="busy"
        @click="confirm"
      >
        {{ stale ? $t('agent.revoke.reload') : $t('agent.revoke.button') }}
      </AButton>
    </template>
  </AModal>
</template>
<style scoped>
.revoke {
  display: grid;
  gap: var(--os-s3);

  & p {
    margin: 0;
  }
}

.revoke-name {
  font-weight: var(--os-w-bold);
  overflow-wrap: anywhere;
}

/* 名称在上，输入框在下。 */
.revoke-reason {
  display: grid;
  gap: var(--os-s1);
}
</style>
