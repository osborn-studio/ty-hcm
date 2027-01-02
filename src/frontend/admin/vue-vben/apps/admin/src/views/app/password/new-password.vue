<script setup lang="ts">
// 新密码的两个格子和规则说明，改密码和用凭据设密码共用。
import type { FreshPassword } from './check';

import { $t } from '@vben/locales';

import { Input } from 'ant-design-vue';

defineProps<{ disabled?: boolean }>(); // 正在提交时不能改
const model = defineModel<FreshPassword>({ required: true }); // 填写的内容
</script>

<template>
  <label>
    <span class="mb-1 block">{{ $t('password.fresh') }}</span>
    <Input.Password
      v-model:value="model.fresh"
      autocomplete="new-password"
      size="large"
      :disabled="disabled"
    />
  </label>
  <!-- 再输一次，防止打错后自己也登不进。 -->
  <label>
    <span class="mb-1 block">{{ $t('password.repeat') }}</span>
    <Input.Password
      v-model:value="model.repeat"
      autocomplete="new-password"
      size="large"
      :disabled="disabled"
    />
  </label>
  <p class="text-muted-foreground m-0 text-sm">{{ $t('password.rule') }}</p>
</template>
