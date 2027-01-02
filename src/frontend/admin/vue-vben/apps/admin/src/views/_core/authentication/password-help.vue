<script setup lang="ts">
// 登录页和绑定页的忘记密码说明。拿到凭据的人在弹窗里自己设新密码，关闭即清。
import { onScopeDispose, ref } from 'vue';

import { $t } from '@vben/locales';

import {
  Button as AButton,
  Modal as AModal,
  Input,
  notification,
} from 'ant-design-vue';

import { selfPassword } from '#/api/composables/password';
import { encryptPassword } from '#/stores/password';
import { passwordNotice } from '#/stores/password-notice';
import { passwordProblem } from '#/views/app/password/check';
import NewPassword from '#/views/app/password/new-password.vue';

const visible = ref(false); // 弹窗是否打开
const busy = ref(false); // 正在提交，防止重复
const username = ref(''); // 登录名
const credential = ref(''); // 当面拿到的凭据
const next = ref({ fresh: '', repeat: '' }); // 两次输入的新密码
const problem = ref<string[]>([]); // 没有设好的说明，一行一句

/** 打开或关闭时都清空，凭据和密码不留到下一次。 */
function show(open: boolean) {
  username.value = '';
  credential.value = '';
  next.value = { fresh: '', repeat: '' };
  problem.value = [];
  visible.value = open;
}
onScopeDispose(() => show(false));

/** 设新密码。不会直接登录，回原来的页面用新密码进。 */
async function use() {
  await selfPassword.UsePasswordReset({
    credential: credential.value.trim(),
    newPassword: encryptPassword(next.value.fresh),
    username: username.value.trim(),
  });
  show(false);
  notification.success({
    description: $t('password.reset.doneText'),
    message: $t('password.reset.done'),
  });
}

/** 先在页面核对，再提交。 */
async function submit() {
  if (busy.value) return;
  const required = [username.value.trim(), credential.value.trim()];
  const found = passwordProblem(next.value, ...required);
  problem.value = found ? [found] : [];
  if (found) return;
  busy.value = true;
  try {
    await use();
  } catch (error) {
    const notice = passwordNotice(error, 'use');
    problem.value = [notice.title, notice.next];
    // 日志只写原因码。
    console.warn('[重置密码] 没有设好新密码', notice.reason);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <div class="mt-4 text-center text-sm">
    <p class="text-muted-foreground m-0">{{ $t('password.forgot') }}</p>
    <AButton class="min-h-11" type="link" @click="show(true)">
      {{ $t('password.reset.open') }}
    </AButton>
    <!-- 提交时不能关闭，避免不知道有没有设好。 -->
    <AModal
      :open="visible"
      :title="$t('password.reset.title')"
      :cancel-button-props="{ disabled: busy }"
      :cancel-text="$t('password.reset.cancel')"
      :closable="!busy"
      :confirm-loading="busy"
      :keyboard="!busy"
      :mask-closable="false"
      :ok-text="$t('password.reset.submit')"
      @cancel="show(false)"
      @ok="submit"
    >
      <div class="flex flex-col gap-3">
        <p class="m-0">{{ $t('password.reset.text') }}</p>
        <label>
          <span class="mb-1 block">{{ $t('password.reset.username') }}</span>
          <Input
            v-model:value="username"
            autocomplete="username"
            size="large"
            :disabled="busy"
          />
        </label>
        <!-- 凭据要照着输，所以显示出来。 -->
        <label>
          <span class="mb-1 block">{{ $t('password.reset.credential') }}</span>
          <Input
            v-model:value="credential"
            autocapitalize="characters"
            autocomplete="one-time-code"
            size="large"
            :disabled="busy"
          />
        </label>
        <NewPassword v-model="next" :disabled="busy" />
        <div v-if="problem.length > 0" role="alert" class="text-destructive">
          <p v-for="line in problem" :key="line" class="m-0">{{ line }}</p>
        </div>
      </div>
    </AModal>
  </div>
</template>
