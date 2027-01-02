<script setup lang="ts">
// 头像菜单里本人解除飞书绑定。要再输一次口令，口令加密后提交，关闭即清。
import type { FeishuNotice as Notice } from '#/stores/feishu/notice';

import { ref } from 'vue';

import { $t } from '@vben/locales';

import { Modal as AModal, Input, notification } from 'ant-design-vue';

import { feishuLogin } from '#/api/composables/feishu';
import { useAuthStore } from '#/stores';
import { feishuNotice } from '#/stores/feishu/notice';
import { encryptPassword } from '#/stores/password';
import FeishuNotice from '#/views/_core/authentication/feishu-notice.vue';

const visible = ref(false); // 弹窗是否打开
const busy = ref(false); // 正在提交，防止重复解绑
const password = ref(''); // 只在弹窗打开时存在
const refusal = ref<Notice>(); // 没有解绑成功

/** 打开或关闭时都清空，口令不留到下一次。 */
function show(next: boolean) {
  password.value = '';
  refusal.value = undefined;
  visible.value = next;
}

/** 已经解绑。当前登录来自飞书时服务器已经收回，要回登录页。 */
async function finish(signedOut: boolean | undefined) {
  show(false);
  if (signedOut) await useAuthStore().leaveFeishu();
  notification.success({
    description: $t('feishu.self.doneText'),
    message: $t('feishu.self.done'),
  });
}

/** 核对口令并解绑。没有成功时清空口令，说明原因。 */
async function submit() {
  if (busy.value || !password.value) return;
  busy.value = true;
  refusal.value = undefined;
  try {
    const { signedOut } = await feishuLogin.UnbindFeishu({
      password: encryptPassword(password.value),
    });
    await finish(signedOut);
  } catch (error) {
    // 口令每次都要重输，日志只写原因码。
    password.value = '';
    refusal.value = feishuNotice(error);
    console.warn('[飞书绑定] 本人没有解绑', refusal.value.reason);
  } finally {
    busy.value = false;
  }
}

// 由头像菜单打开。
defineExpose({ open: () => show(true) });
</script>

<template>
  <!-- 提交时不能关闭，避免不知道有没有解绑。 -->
  <AModal
    :open="visible"
    :title="$t('feishu.self.title')"
    :cancel-text="$t('feishu.self.cancel')"
    :ok-text="$t('feishu.self.submit')"
    :ok-button-props="{ danger: true, disabled: !password }"
    :confirm-loading="busy"
    :closable="!busy"
    :mask-closable="false"
    @cancel="show(false)"
    @ok="submit"
  >
    <!-- 先说明后果，再要口令。 -->
    <div class="feishu-unlink">
      <p>{{ $t('feishu.self.text') }}</p>
      <label>
        <span>{{ $t('feishu.self.password') }}</span>
        <Input.Password
          v-model:value="password"
          autocomplete="current-password"
          :disabled="busy"
          :placeholder="$t('feishu.self.passwordTip')"
          @press-enter="submit"
        />
      </label>
      <!-- 没有成功时写明原因和下一步。 -->
      <FeishuNotice :notice="refusal" />
    </div>
  </AModal>
</template>

<style scoped>
.feishu-unlink {
  display: flex;
  flex-direction: column;
  gap: var(--os-s3);
}

.feishu-unlink p {
  margin: 0;
}

/* 名称在输入框上面，点名称也能开始输入。口令框的外壳也是这个标签，不能一起改。 */
.feishu-unlink label > span:first-child {
  display: block;
  margin-bottom: var(--os-s1);
  font-weight: var(--os-w-medium);
}
</style>
