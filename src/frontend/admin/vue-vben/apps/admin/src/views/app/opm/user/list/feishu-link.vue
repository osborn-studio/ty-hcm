<script setup lang="ts">
// 用户管理里的飞书绑定：看状态和时间，填原因后解绑。不显示任何飞书编号。
import type { hcmservicev1_FeishuLinkView as LinkView } from '#/api/generated/hcm/admin/service/v1';
import type { FeishuNotice as Notice } from '#/stores/feishu/notice';

import { computed, onMounted, ref } from 'vue';

import { $t } from '@vben/locales';
import { formatDate } from '@vben/utils';

import {
  Button as AButton,
  Modal as AModal,
  Input,
  notification,
} from 'ant-design-vue';

import { feishuLinks } from '#/api/composables/feishu';
import { OsStatus } from '#/components/os';
import { feishuNotice } from '#/stores/feishu/notice';
import FeishuNotice from '#/views/_core/authentication/feishu-notice.vue';

const props = defineProps<{ userId: number }>(); // 当前编辑的账号
const link = ref<LinkView>(); // 服务器返回的绑定状态
const failure = ref<Notice>(); // 没有读到状态
const refusal = ref<Notice>(); // 没有解绑成功
const open = ref(false); // 解绑弹窗
const busy = ref(false); // 正在提交，防止重复解绑
const reason = ref(''); // 解绑原因，进业务记录

// 没有权限或没有开启飞书登录时，整块不显示。
const hidden = computed(() =>
  ['ACCOUNT_FORBIDDEN', 'FEISHU_DISABLED'].includes(
    failure.value?.reason ?? '',
  ),
);
// 看到的绑定已经不是最新的，不能再用它解绑。
const stale = computed(() =>
  ['FEISHU_LINK_CHANGED', 'FEISHU_NOT_BOUND'].includes(
    refusal.value?.reason ?? '',
  ),
);
const time = computed(() =>
  formatDate(link.value?.linkedAt ?? '', 'YYYY-MM-DD HH:mm'),
);

/** 读取当前状态。 */
async function load() {
  failure.value = undefined;
  link.value = undefined;
  try {
    link.value = await feishuLinks.ReadFeishuLink({ userId: props.userId });
  } catch (error) {
    failure.value = feishuNotice(error);
    console.warn('[飞书绑定] 没有读到状态', failure.value.reason);
  }
}

/** 打开弹窗，每次都要重新填原因。 */
function ask() {
  reason.value = '';
  refusal.value = undefined;
  open.value = true;
}

/** 带上页面看到的绑定编号解绑，避免解掉刚换的新绑定。 */
async function remove() {
  busy.value = true;
  refusal.value = undefined;
  try {
    link.value = await feishuLinks.UnbindFeishuLink({
      linkId: link.value?.linkId,
      reason: reason.value.trim(),
      userId: props.userId,
    });
    // 服务器返回解绑后的状态，不用再读一次。
    open.value = false;
    notification.success({ message: $t('feishu.admin.done') });
  } catch (error) {
    refusal.value = feishuNotice(error);
    console.warn('[飞书绑定] 没有解绑', refusal.value.reason);
  } finally {
    busy.value = false;
  }
}

/** 弹窗的确认按钮：绑定已变化时重新读取，否则解绑。 */
async function confirm() {
  if (busy.value) return;
  if (!stale.value) return remove();
  open.value = false;
  await load();
}

onMounted(load);
</script>

<template>
  <div v-if="!hidden" class="link">
    <!-- 没有读到时不猜状态。 -->
    <template v-if="failure">
      <FeishuNotice class="link-notice" :notice="failure" />
      <AButton @click="load">{{ $t('feishu.admin.reload') }}</AButton>
    </template>
    <span v-else-if="!link" role="status" class="link-hint">
      {{ $t('feishu.admin.loading') }}
    </span>
    <span v-else-if="!link.linked" class="link-hint">
      {{ $t('feishu.admin.unlinked') }}
    </span>
    <!-- 只显示状态和时间。 -->
    <template v-else>
      <OsStatus kind="good">{{ $t('feishu.admin.linked') }}</OsStatus>
      <span class="link-hint">
        {{ $t('feishu.admin.linkedAt', { time }) }}
      </span>
      <AButton @click="ask">{{ $t('feishu.admin.remove') }}</AButton>
    </template>
  </div>
  <!-- 绑定已变化时，确认按钮换成重新读取。 -->
  <AModal
    v-model:open="open"
    :title="$t('feishu.admin.title')"
    :cancel-text="$t('feishu.admin.cancel')"
    :ok-text="$t(stale ? 'feishu.admin.reload' : 'feishu.admin.remove')"
    :ok-button-props="{ danger: !stale, disabled: !stale && !reason.trim() }"
    :confirm-loading="busy"
    :closable="!busy"
    :mask-closable="false"
    @ok="confirm"
  >
    <!-- 先说明后果，再要原因。 -->
    <div class="unlink">
      <p>{{ $t('feishu.admin.text') }}</p>
      <label class="unlink-reason">
        <span>{{ $t('feishu.admin.reason') }}</span>
        <Input.TextArea
          v-model:value="reason"
          :disabled="busy || stale"
          :maxlength="500"
          :placeholder="$t('feishu.admin.reasonTip')"
          :rows="3"
        />
      </label>
      <!-- 没有成功时写明原因和下一步。 -->
      <FeishuNotice :notice="refusal" />
    </div>
  </AModal>
</template>
<style scoped>
/* 状态、时间和按钮放在一行，放不下时换行。 */
.link {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2) var(--os-s3);
  align-items: center;
  margin-bottom: var(--os-s4);
  font-size: var(--os-t-sm);
}

.link-notice {
  width: 100%;
}

.link-hint {
  color: var(--os-ink-2);
}

.unlink {
  display: grid;
  gap: var(--os-s3);

  & p {
    margin: 0;
  }
}

/* 名称在上，输入框在下。 */
.unlink-reason {
  display: grid;
  gap: var(--os-s1);
}
</style>
