<script lang="ts" setup>
// 预览阶段只读，不渲染任何可修改的角色字段。
import type { ImpactValues, RoleAction } from './role-form';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { validImpact } from './role-form';

const props = defineProps<{
  /** 已选择操作。 */
  action: RoleAction;
  /** 服务端计算的影响摘要。 */
  impact: ImpactValues;
  /** 本次预览的角色名。 */
  name: string;
  /** 正在确认时锁定交互。 */
  pending: boolean;
}>();
const emit = defineEmits(['back', 'cancel', 'confirm']);

// 使用原始字符串展示，避免超长整数丢失精度。
const categories = ['members', 'rules', 'tasks'] as const;
const ready = computed(() => validImpact(props.action, props.impact));
</script>

<template>
  <section aria-live="polite">
    <h2 class="mb-2 text-lg font-semibold">{{ $t('hcm.role.preview') }}</h2>
    <p class="text-muted-foreground break-words">
      {{ $t(`hcm.action.${action}`) }} · {{ name }}
    </p>

    <dl class="my-5 grid gap-4 rounded-lg border p-4">
      <div
        v-for="key in categories"
        :key="key"
        class="flex items-center justify-between gap-3"
      >
        <dt>{{ $t(`hcm.role.${key}`) }}</dt>
        <dd class="break-all font-semibold tabular-nums">
          {{ impact[key] ?? '—' }}
        </dd>
      </div>
    </dl>
    <p v-if="!ready" class="text-destructive" role="alert">
      {{ $t('hcm.role.unavailable') }}
    </p>
    <p v-else class="text-muted-foreground">{{ $t(`hcm.impact.${action}`) }}</p>

    <div class="mt-6 flex flex-wrap justify-end gap-2">
      <a-button
        :disabled="pending"
        data-action="cancel"
        @click="emit('cancel')"
      >
        {{ $t('hcm.role.cancel') }}
      </a-button>
      <a-button :disabled="pending" @click="emit('back')">
        {{ $t('hcm.role.back') }}
      </a-button>
      <a-button
        :danger="action === 'ARCHIVE' || action === 'DISABLE'"
        :disabled="pending || !ready"
        :loading="pending"
        data-action="confirm"
        type="primary"
        @click="emit('confirm')"
      >
        {{ $t(`hcm.confirm.${action}`) }}
      </a-button>
    </div>
  </section>
</template>
