<script setup lang="ts">
// 短码允许页。短码从网址或本人输入得到，只在本页内存里；不自动查看，不自动允许。
import type { Choice } from './choice';

import type { hcmservicev1_AgentLoginView as LoginView } from '#/api/generated/hcm/admin/service/v1';
import type { AgentNotice } from '#/stores/agent/notice';

import { computed, nextTick, ref, shallowRef, watch } from 'vue';
import { onBeforeRouteUpdate, useRouter } from 'vue-router';

import { $t } from '@vben/locales';
import { useUserStore } from '@vben/stores';

import { Button as AButton, Input } from 'ant-design-vue';

// 接口、失败说明和短码的去留。
import { agentAccess } from '#/api/composables/agent';
import { OsCard, OsPage } from '#/components/os';
import { agentNotice, outcomeLost } from '#/stores/agent/notice';
import { requestKeys } from '#/stores/agent/request-key';
import { AGENT_TOOLS_PATH, takeVisit } from '#/stores/agent/visit';

import { decisionOf, normalCode } from './choice';
import LoginNotice from './login-notice.vue';
import LoginReview from './login-review.vue';
import { deviceText, scopesText } from './presentation';

defineOptions({ name: 'AgentLogin' });
// 本人的决定：允许或拒绝。
type Decision = 'ALLOW' | 'DENY';

const user = useUserStore();
const router = useRouter();
const box = ref<HTMLElement>(); // 本页内容，切换步骤时在里面移动焦点
const typed = ref(takeVisit() ?? ''); // 输入框里的短码
const request = shallowRef<LoginView>(); // 查到的登录申请
const pending = ref<Decision>(); // 已经提交但结果不明的决定
const finished = ref<{ decision: Decision; text: string }>(); // 已经办完
const notice = ref<AgentNotice>(); // 没有办成的说明
const busy = ref(false); // 正在等服务器
const { keyOf, renew } = requestKeys(); // 同样内容重试用同一个编号
let round = 0; // 换人或换短码后，迟到的结果作废

const code = computed(() => normalCode(typed.value));
const account = computed(
  () => user.userInfo?.realname || user.userInfo?.username,
);

/** 从头开始，不留上一次的短码、选择和结果。 */
function restart(next = '') {
  round += 1;
  typed.value = next;
  request.value = undefined;
  pending.value = undefined;
  finished.value = undefined;
  notice.value = undefined;
  busy.value = false;
}

/** 发一次请求。正在等时不再发，中途换了人或短码就不再显示结果。 */
async function send<T>(
  call: () => Promise<T>,
  accept: (result: T) => void,
  refuse: (shown: AgentNotice) => void,
) {
  if (busy.value) return;
  const mine = round;
  busy.value = true;
  notice.value = undefined;
  try {
    const result = await call();
    if (mine === round) accept(result);
  } catch (error) {
    // 日志只写原因码，不写短码和服务器原文。
    const shown = agentNotice(error);
    console.warn('[AI 工具] 短码登录没有办成', shown.reason);
    if (mine === round) refuse(shown);
  } finally {
    if (mine === round) busy.value = false;
  }
}

/** 查看短码。不完整的不发，输错会计次数。 */
function look() {
  const userCode = code.value;
  if (!userCode) return;
  return send(
    () => agentAccess.ReadAgentLogin({ userCode }),
    (result) => {
      request.value = result;
    },
    (shown) => {
      notice.value = shown;
    },
  );
}

/** 办完以后马上清掉短码，只留一句说明。 */
function finish(decision: Decision, choice: Choice) {
  const text = $t('agent.login.allowedScopes', {
    count: choice.days,
    device: deviceText(request.value?.deviceName),
    items: scopesText(choice.scopes),
  });
  restart();
  finished.value = { decision, text: decision === 'ALLOW' ? text : '' };
}

/** 没有办成。结果不明时锁住选项，其余由本人改了再来。 */
function refuse(decision: Decision, shown: AgentNotice) {
  const gone = shown.reason === 'AGENT_CODE_INVALID';
  // 上一次可能已经允许成功，不能说成没有。
  const lost = gone && pending.value === 'ALLOW';
  notice.value = lost ? outcomeLost() : shown;
  pending.value = shown.unsure ? decision : undefined;
  // 编号和内容对不上，下次要换新的。
  if (shown.reason === 'AGENT_REQUEST_CONFLICT') renew();
  // 看到的内容已经不对，要重新查看。
  if (gone || shown.reason === 'AGENT_SCOPE_CHANGED') request.value = undefined;
}

/** 提交本人的决定。 */
function decide(decision: Decision, choice: Choice) {
  const input = decisionOf(code.value ?? '', decision, choice);
  return send(
    () => agentAccess.DecideAgentLogin({ ...input, requestKey: keyOf(input) }),
    () => finish(decision, choice),
    (shown) => refuse(decision, shown),
  );
}

/** 去「AI 工具」页核对或撤销。 */
function openTools() {
  return router.push(AGENT_TOOLS_PATH);
}

// 换账号登录后从头开始，输入框也清空。
watch(
  () => user.userInfo?.id,
  () => restart(),
);
// 页面开着时又打开了新网址。
onBeforeRouteUpdate(() => restart(takeVisit()));
// 说明出现后会把按钮往下推，推出屏幕时跟着滚过去。
watch(notice, async () => {
  await nextTick();
  const actions = box.value?.querySelector('[data-actions]');
  if (notice.value) actions?.scrollIntoView({ block: 'nearest' });
});
// 换步骤后焦点跟着走，键盘和读屏从新内容开始。
watch([request, finished], async () => {
  await nextTick();
  const part = box.value?.querySelector<HTMLElement>('[data-focus]');
  const heading = part?.querySelector('h2');
  // 标题平时不能聚焦，只在这时接一下。输入框没有标题，直接聚焦。
  if (heading) heading.tabIndex = -1;
  (heading ?? part)?.focus();
});
</script>

<template>
  <OsPage :title="$t('agent.login.title')">
    <!-- 先让本人看清登录的是哪个账号。 -->
    <template v-if="account" #description>
      <span class="login-account">
        {{ $t('agent.login.account', { name: account }) }}
      </span>
    </template>
    <div ref="box" class="login">
      <!-- 查到以后核对和选择。 -->
      <LoginReview
        v-if="request"
        :busy="busy"
        :pending="pending"
        :request="request"
        @another="restart()"
        @decide="decide"
      >
        <LoginNotice :notice="notice" @tools="openTools" />
      </LoginReview>

      <!-- 输入短码，回车等于点「查看」。 -->
      <OsCard v-else-if="!finished" :title="$t('agent.login.code')">
        <div class="login-step">
          <p>{{ $t('agent.login.text') }}</p>
          <!-- 浏览器不记住、不改写输入的短码。 -->
          <Input
            id="agent-code"
            v-model:value="typed"
            data-focus
            class="login-code"
            :aria-label="$t('agent.login.code')"
            autocapitalize="characters"
            autocomplete="off"
            :disabled="busy"
            :maxlength="32"
            :placeholder="$t('agent.login.codeTip')"
            :spellcheck="false"
            @press-enter="look"
          />
          <!-- 说明紧挨着输入框。 -->
          <LoginNotice :notice="notice" @tools="openTools" />
          <!-- 短码不完整时不能点，免得白白计入输错次数。 -->
          <AButton
            type="primary"
            class="login-main"
            :disabled="!code"
            :loading="busy"
            @click="look"
          >
            {{ $t('agent.login.view') }}
          </AButton>
        </div>
      </OsCard>

      <!-- 办完了，只告诉本人回到终端。结果在终端里看，本页不跳转。 -->
      <OsCard
        v-else
        data-focus
        :title="
          finished.decision === 'ALLOW'
            ? $t('agent.login.allowed')
            : $t('agent.login.denied')
        "
      >
        <div class="login-step">
          <p>
            {{
              finished.decision === 'ALLOW'
                ? $t('agent.login.allowedText')
                : $t('agent.login.deniedText')
            }}
          </p>
          <p v-if="finished.text" class="login-note">{{ finished.text }}</p>
          <!-- 允许以后随时可以撤销。 -->
          <AButton
            v-if="finished.decision === 'ALLOW'"
            class="login-main"
            @click="openTools"
          >
            {{ $t('agent.login.openTools') }}
          </AButton>
        </div>
      </OsCard>
    </div>
  </OsPage>
</template>
<style scoped>
/* 太宽时名称和内容离得远，不好对着看。 */
.login {
  display: flex;
  flex-direction: column;
  gap: var(--os-s4);
  width: 100%;
  max-width: 720px;
}

/* 标题只在换步骤时接住焦点，不画框。 */
.login :deep(h2:focus) {
  outline: none;
}

.login-account,
.login-note {
  overflow-wrap: anywhere;
}

.login-step {
  display: grid;
  gap: var(--os-s3);

  & p {
    margin: 0;
  }
}

.login-note {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

/* 等宽字体，一个字母一个字母好核对。 */
.login-code {
  font-family: ui-monospace, monospace;
}

/* 电脑上按钮保持原宽，手机上占满一行。 */
.login-main {
  justify-self: start;

  @media (width <= 760px) {
    justify-self: stretch;
  }
}
</style>
