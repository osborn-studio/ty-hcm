<script setup lang="ts">
// 登录页内首次激活，不创建携带凭据的路由或本地缓存。
import { onScopeDispose, ref } from 'vue';

import { $t } from '@vben/locales';

import { Modal as AModal, notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';

import { useActivation } from './my-entry-activation';

const { busy, consume, failure, clear, pending } = useActivation();
const open = ref(false); // 只在手动打开后输入凭据
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  layout: 'vertical',
  wrapperClass: 'grid-cols-1',
  schema: ['issueNo', 'credential', 'password', 'repeat'].map((fieldName) => ({
    fieldName,
    label: $t(`myEntry.${fieldName}`),
    rules: 'required',
    component: fieldName === 'issueNo' ? 'Input' : 'InputPassword',
    componentProps: {
      autocomplete: fieldName === 'credential' ? 'one-time-code' : 'off',
    },
  })),
});

// 关闭时立即清空所有敏感输入。
function close() {
  open.value = false;
  clear();
  void form.resetForm();
}
onScopeDispose(close);

// 密码只用于当次设密，通过后返回原登录页。
async function submit() {
  if (busy.value || pending.value) return;
  const { valid } = await form.validate();
  if (!valid) return;
  const values = await form.getValues();
  const ok = await consume({
    issueNo: String(values.issueNo),
    token: String(values.credential),
    password: String(values.password),
    repeat: String(values.repeat),
  });
  if (!ok) return;
  close();
  notification.success({ message: $t('myEntry.login') });
}
</script>

<template>
  <a-button block type="link" @click="open = true">
    {{ $t('myEntry.activate') }}
  </a-button>
  <AModal
    :open="open"
    :title="$t('myEntry.activate')"
    :confirm-loading="busy"
    :ok-button-props="{ disabled: pending }"
    :ok-text="$t('myEntry.activate')"
    :cancel-text="$t('myEntry.cancel')"
    :closable="!busy"
    :mask-closable="false"
    @cancel="close"
    @ok="submit"
  >
    <p>{{ $t('myEntry.activationHelp') }}</p>
    <Form />
    <p class="text-muted-foreground">{{ $t('myEntry.passwordHelp') }}</p>
    <p v-if="failure || pending" role="alert" class="text-destructive">
      {{ failure || $t('myEntry.activationUnknown') }}
    </p>
  </AModal>
</template>
