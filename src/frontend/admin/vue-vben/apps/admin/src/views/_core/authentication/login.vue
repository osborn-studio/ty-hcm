<script lang="ts" setup>
import { computed } from 'vue';

import { AuthenticationLogin } from '@vben/common-ui';

import { useAuthStore } from '#/stores';

import { accountForm } from './account-form';
// 飞书登录关闭时，按钮不显示，口令登录不变。
import FeishuLogin from './feishu-login.vue';
// 首次激活沿用原登录页，不携带账号参数。
import MyEntryActivation from './my-entry-activation.vue';
import PasswordHelp from './password-help.vue';

defineOptions({ name: 'Login' });

const authStore = useAuthStore();

const formSchema = computed(accountForm);
</script>

<template>
  <div>
    <!-- 只能有一个根节点，注释也不能放在外面，否则切到飞书处理页时画面是空的。 -->
    <AuthenticationLogin
      :form-schema="formSchema"
      :loading="authStore.loginLoading"
      :show-code-login="false"
      :show-forget-password="false"
      :show-qrcode-login="false"
      :show-register="false"
      :show-third-party-login="false"
      @submit="authStore.authLogin"
    />
    <FeishuLogin />
    <MyEntryActivation />
    <PasswordHelp />
  </div>
</template>
