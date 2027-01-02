<script setup lang="ts">
// 首次用飞书登录时，用 HR 账号和口令确认身份。凭据只在内存里，不显示在页面上。
import { computed, ref, watch } from 'vue';

import { AuthenticationLogin } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { Button as AButton } from 'ant-design-vue';

import { useFeishuFlow } from '#/stores/feishu/login-flow';

import { accountForm } from './account-form';
import AuthLead from './auth-lead.vue';
import FeishuNotice from './feishu-notice.vue';
import MyEntryActivation from './my-entry-activation.vue';
import PasswordHelp from './password-help.vue';

const { bind, busy, leave, notice, page } = useFeishuFlow();
const login = ref<InstanceType<typeof AuthenticationLogin>>(); // 共用登录表单
const formSchema = computed(accountForm);

/** 提交账号和口令。 */
function submit(values: Record<string, unknown>) {
  return bind({
    password: String(values.password),
    username: String(values.username),
  });
}

// 没有通过时清空口令，账号留着不用重输。
watch(notice, (shown) => {
  if (shown) login.value?.getFormApi().setFieldValue('password', '', false);
});
</script>

<template>
  <div>
    <!-- 沿用登录页的表单，关掉绑定时用不到的功能。 -->
    <AuthenticationLogin
      ref="login"
      :form-schema="formSchema"
      :loading="busy"
      :show-code-login="false"
      :show-forget-password="false"
      :show-qrcode-login="false"
      :show-register="false"
      :show-remember-me="false"
      :show-third-party-login="false"
      :submit-button-text="$t('feishu.bind.submit')"
      @submit="submit"
    >
      <!-- 标题区换成绑定说明。 -->
      <template #title>
        <AuthLead class="feishu-bind-lead" :title="$t('feishu.bind.title')">
          <!-- 先确认是不是自己的飞书，再输口令。 -->
          <p class="auth-lead-key">
            {{ $t('feishu.bind.identity', { name: page?.displayName ?? '' }) }}
          </p>
          <p>{{ $t('feishu.bind.text') }}</p>
          <FeishuNotice :notice="notice" />
        </AuthLead>
      </template>
    </AuthenticationLogin>
    <!-- 绑定不了的人要知道找谁。 -->
    <p class="feishu-bind-help">{{ $t('feishu.bind.help') }}</p>
    <AButton block @click="leave">{{ $t('feishu.usePassword') }}</AButton>
    <!-- 待入职的人先激活账号，再回来绑定。 -->
    <MyEntryActivation />
    <PasswordHelp />
  </div>
</template>

<style scoped>
.feishu-bind-lead {
  margin-bottom: var(--os-s5);
}

.feishu-bind-help {
  margin: var(--os-s4) 0 var(--os-s3);
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}
</style>
