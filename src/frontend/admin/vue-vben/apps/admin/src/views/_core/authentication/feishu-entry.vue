<script setup lang="ts">
// 飞书处理页：在飞书里打开、浏览器授权回来，都到这里。随时可以改用口令。
import { onBeforeUnmount, onMounted } from 'vue';
import { useRouter } from 'vue-router';

import { LOGIN_PATH } from '@vben/constants';
import { $t } from '@vben/locales';

import { Button as AButton } from 'ant-design-vue';

import { autoHeld, claimAuto, inFeishu } from '#/stores/feishu/auto-login';
import { offerEntry, takeLanding } from '#/stores/feishu/landing';
import { useFeishuFlow } from '#/stores/feishu/login-flow';

import AuthLead from './auth-lead.vue';
import FeishuBind from './feishu-bind.vue';
import FeishuNotice from './feishu-notice.vue';

defineOptions({ name: 'FeishuEntry' });

const router = useRouter();
const { cancel, land, leave, notice, phase } = useFeishuFlow();

/** 取出要处理的内容。刷新后没有内容，在飞书里按自动登录试一次。 */
function take() {
  const landing = takeLanding();
  if (landing || !inFeishu() || autoHeld() || !claimAuto()) return landing;
  offerEntry({ auto: true });
  return takeLanding();
}

/** 去登录页。已经登录时，由路由守卫带到首页。 */
function openLogin() {
  return router.replace(LOGIN_PATH);
}

onMounted(() => {
  const landing = take();
  // 普通浏览器打开飞书入口时不加载飞书脚本，直接去登录页。
  if (!landing || (landing.kind === 'entry' && !inFeishu())) void openLogin();
  else void land(landing);
});
// 离开后停掉，绑定凭据不留在内存里。
onBeforeUnmount(cancel);
</script>

<template>
  <div>
    <FeishuBind v-if="phase === 'bind'" />
    <!-- 设备上还有登录时由本人选，不自动进入别人的账号。 -->
    <div v-else-if="phase === 'held'" class="feishu-entry">
      <AuthLead :title="$t('feishu.keepTitle')">
        <FeishuNotice :notice="notice" />
        <p>{{ $t('feishu.keepText') }}</p>
      </AuthLead>
      <AButton block type="primary" @click="openLogin">
        {{ $t('feishu.keepCurrent') }}
      </AButton>
      <AButton block @click="leave">{{ $t('feishu.leaveCurrent') }}</AButton>
    </div>
    <!-- 等待时也给出口令登录，不会卡住。 -->
    <div v-else class="feishu-entry">
      <AuthLead role="status" :title="$t('feishu.working')">
        <p>{{ $t('feishu.workingText') }}</p>
      </AuthLead>
      <!-- 取消当前过程，迟到的结果作废。 -->
      <AButton block @click="leave">{{ $t('feishu.usePassword') }}</AButton>
    </div>
  </div>
</template>

<style scoped>
.feishu-entry {
  display: flex;
  flex-direction: column;
  gap: var(--os-s4);
}
</style>
