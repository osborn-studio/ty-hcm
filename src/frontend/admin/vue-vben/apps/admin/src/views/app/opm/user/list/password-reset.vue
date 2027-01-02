<script setup lang="ts">
// 用户编辑页的重置密码。当面核对本人后发一次性凭据，新密码由本人自己设。
import type {
  hcmservicev1_PasswordResetState as State,
  hcmservicev1_PasswordResetTicket as Ticket,
} from '#/api/generated/hcm/admin/service/v1';
import type { PasswordNotice } from '#/stores/password-notice';

import {
  computed,
  onMounted,
  onScopeDispose,
  ref,
  shallowRef,
  watch,
} from 'vue';

import { $t } from '@vben/locales';
import { formatDate } from '@vben/utils';

import { Button as AButton, Modal as AModal } from 'ant-design-vue';

import { passwordResets } from '#/api/composables/password';
import { OsFacts, OsNotice } from '#/components/os';
import { passwordNotice } from '#/stores/password-notice';

const props = defineProps<{
  status?: string; // 账号状态，停用或启用以后重新读取
  userId: number; // 当前编辑的账号
}>();
const state = ref<State>(); // 服务器说能不能重置
const failure = ref<PasswordNotice>(); // 没有读到能不能重置
const open = ref(false); // 说明和凭据共用一个弹窗
const busy = ref(false); // 正在发，防止重复
const ticket = shallowRef<Ticket>(); // 只在弹窗打开时存在
const problem = ref<string[]>([]); // 没有发出的说明，一行一句

// 没有用户管理权限或还没激活的账号，整块不显示。
const hidden = computed(() =>
  ['ACCOUNT_FORBIDDEN', 'ACCOUNT_NOT_FOUND'].includes(
    failure.value?.reason ?? '',
  ),
);
// 不能重置时写明原因和怎么办。
const blocked = computed(() => {
  if (!state.value || state.value.allowed) return '';
  const { next, title } = passwordNotice(
    { code: 409, reason: state.value.reason },
    'issue',
  );
  return $t('password.admin.blocked', { next, title });
});
// 凭据四个字一段，方便手抄。本人输入时带不带短横都认。
const facts = computed(() => [
  {
    key: 'username',
    label: $t('password.reset.username'),
    value: ticket.value?.username,
  },
  {
    key: 'credential',
    label: $t('password.reset.credential'),
    value: ticket.value?.credential?.match(/.{1,4}/g)?.join('-'),
  },
  {
    key: 'expires',
    label: $t('password.admin.expires'),
    value: formatDate(ticket.value?.expiresAt ?? '', 'YYYY-MM-DD HH:mm'),
  },
]);

/** 问服务器能不能重置，页面不自己判断。 */
async function load() {
  failure.value = undefined;
  state.value = undefined;
  try {
    const { userId } = props;
    state.value = await passwordResets.ReadPasswordReset({ userId });
  } catch (error) {
    failure.value = passwordNotice(error, 'issue');
    console.warn('[重置密码] 没有读到能不能重置', failure.value.reason);
  }
}
onMounted(load);
watch(() => props.status, load);

/** 打开或关闭时都清空，凭据关掉就没有。 */
function show(next: boolean) {
  ticket.value = undefined;
  problem.value = [];
  open.value = next;
}
onScopeDispose(() => show(false));

/** 关掉弹窗。刚才没有发出的，重新看能不能重置。 */
function close() {
  const again = problem.value.length > 0;
  show(false);
  if (again) void load();
}

/** 发凭据。发出后旧密码和旧登录马上失效。 */
async function issue() {
  if (busy.value) return;
  busy.value = true;
  problem.value = [];
  try {
    const { userId } = props;
    ticket.value = await passwordResets.IssuePasswordReset({ userId });
  } catch (error) {
    const notice = passwordNotice(error, 'issue');
    problem.value = [notice.title, notice.next];
    // 日志只写原因码。
    console.warn('[重置密码] 没有发出凭据', notice.reason);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <div v-if="failure && !hidden" class="reset">
    <!-- 没有读到时不猜。 -->
    <span>{{ $t('password.admin.unread') }}</span>
    <AButton @click="load">{{ $t('password.admin.reload') }}</AButton>
  </div>
  <div v-else-if="state" class="reset">
    <AButton v-if="state.allowed" @click="show(true)">
      {{ $t('password.admin.open') }}
    </AButton>
    <span v-else>{{ blocked }}</span>
  </div>
  <!-- 凭据不放进标题、通知或日志。正在发时不能关闭，按 Esc 也不行。 -->
  <AModal
    :open="open"
    :title="$t('password.admin.title')"
    :closable="!busy"
    :keyboard="!busy"
    :mask-closable="false"
    @cancel="close"
  >
    <div class="flex flex-col gap-3">
      <template v-if="ticket">
        <p class="m-0">{{ $t('password.admin.give') }}</p>
        <OsFacts :rows="facts" />
        <OsNotice kind="warn">{{ $t('password.admin.once') }}</OsNotice>
      </template>
      <!-- 发之前先说明后果。 -->
      <p v-else class="m-0">{{ $t('password.admin.text') }}</p>
      <OsNotice v-if="problem.length > 0" kind="bad">
        <p v-for="line in problem" :key="line" class="m-0">{{ line }}</p>
      </OsNotice>
    </div>
    <template #footer>
      <AButton :disabled="busy" @click="close">
        {{ $t(ticket ? 'password.admin.close' : 'password.admin.cancel') }}
      </AButton>
      <AButton
        v-if="!ticket"
        danger
        type="primary"
        :loading="busy"
        @click="issue"
      >
        {{ $t('password.admin.confirm') }}
      </AButton>
    </template>
  </AModal>
</template>

<style scoped>
/* 与下面的飞书绑定同样的一行，放不下时换行。 */
.reset {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2) var(--os-s3);
  align-items: center;
  margin-bottom: var(--os-s4);
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}
</style>
