<script setup lang="ts">
// 本人修改密码。改好后服务器结束所有登录，这里只清理本地，回登录页。
import { ref } from 'vue';

import { $t } from '@vben/locales';

import { Button as AButton, Input, notification } from 'ant-design-vue';

import { selfPassword } from '#/api/composables/password';
import { OsCard, OsNotice, OsPage } from '#/components/os';
import { useAuthStore } from '#/stores';
import { encryptPassword } from '#/stores/password';
import { passwordNotice } from '#/stores/password-notice';

import { passwordProblem } from './check';
import NewPassword from './new-password.vue';

defineOptions({ name: 'ChangePassword' });

const old = ref(''); // 旧密码
const next = ref({ fresh: '', repeat: '' }); // 两次输入的新密码
const busy = ref(false); // 正在提交，防止重复
const problem = ref<string[]>([]); // 没有改好的说明，一行一句

/** 填得不对时返回要提示的文字。 */
function check() {
  const found = passwordProblem(next.value, old.value);
  if (found || next.value.fresh !== old.value) return found;
  return $t('password.check.same');
}

/** 改密码。两个密码都加密后再提交。 */
async function change() {
  await selfPassword.ChangePassword({
    newPassword: encryptPassword(next.value.fresh),
    oldPassword: encryptPassword(old.value),
  });
  await useAuthStore().leaveRevoked();
  notification.success({
    description: $t('password.doneText'),
    message: $t('password.done'),
  });
}

/** 提交。旧密码不对时只清空旧密码，新密码不用重填。 */
async function submit() {
  if (busy.value) return;
  const found = check();
  problem.value = found ? [found] : [];
  if (found) return;
  busy.value = true;
  try {
    await change();
  } catch (error) {
    const notice = passwordNotice(error, 'change');
    problem.value = [notice.title, notice.next];
    if (notice.reason === 'PASSWORD_WRONG') old.value = '';
    // 日志只写原因码。
    console.warn('[修改密码] 没有改好', notice.reason);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <OsPage :description="$t('password.text')" :title="$t('password.title')">
    <OsCard :title="$t('password.card')">
      <form class="password-form" @submit.prevent="submit">
        <label>
          <span class="mb-1 block">{{ $t('password.old') }}</span>
          <Input.Password
            v-model:value="old"
            autocomplete="current-password"
            size="large"
            :disabled="busy"
          />
        </label>
        <NewPassword v-model="next" :disabled="busy" />
        <!-- 没有改好时写明原因和下一步。 -->
        <OsNotice v-if="problem.length > 0" kind="bad">
          <p v-for="line in problem" :key="line" class="m-0">{{ line }}</p>
        </OsNotice>
        <AButton html-type="submit" size="large" type="primary" :loading="busy">
          {{ $t('password.submit') }}
        </AButton>
      </form>
    </OsCard>
  </OsPage>
</template>
<style scoped>
/* 电脑上不拉满，手机上占满一行。 */
.password-form {
  display: flex;
  flex-direction: column;
  gap: var(--os-s4);
  max-width: 420px;
}
</style>
