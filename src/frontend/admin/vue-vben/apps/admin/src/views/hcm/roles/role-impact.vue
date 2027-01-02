<script lang="ts" setup>
// 预览阶段只读，不渲染任何可修改的角色字段。
import type { ImpactValues, RoleAction } from './role-form';

import type { OsChangeRow } from '#/components/os/os-change.vue';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { OsChange, OsFacts, OsNotice } from '#/components/os';

import { countText } from '../allocations/show';
import { validImpact } from './role-form';

const props = defineProps<{
  /** 已选择操作。 */
  action: RoleAction;
  /** 改前改后，新增时没有。 */
  changes?: OsChangeRow[];
  /** 服务端计算的影响摘要。 */
  impact: ImpactValues;
  /** 本次预览的角色名。 */
  name: string;
  /** 正在确认时锁定交互。 */
  pending: boolean;
}>();
const emit = defineEmits(['back', 'cancel', 'confirm']);

const ready = computed(() => validImpact(props.action, props.impact));

// 使用原始字符串展示，避免超长整数丢失精度；没读到就写没有读到。
const facts = computed(() =>
  (['members', 'rules', 'tasks'] as const).map((key) => ({
    key,
    label: $t(`hcm.role.${key}`),
    value: countText(props.impact[key]),
  })),
);

// 停用和归档会收回权限，用留意提醒；其他动作只作说明。
const taking = computed(
  () => props.action === 'ARCHIVE' || props.action === 'DISABLE',
);
</script>

<template>
  <section aria-live="polite" class="role-impact">
    <header>
      <h2>{{ $t('hcm.role.preview') }}</h2>
      <p>{{ $t(`hcm.action.${action}`) }} · {{ name }}</p>
    </header>

    <!-- 先写后果，再写改前改后，最后是影响数量。 -->
    <OsNotice :kind="taking ? 'warn' : 'note'">
      {{ $t(`hcm.impact.${action}`) }}
      <template v-if="action === 'ARCHIVE'">
        {{ $t('osAccess.hcm.noUndo') }}
      </template>
    </OsNotice>
    <OsChange v-if="changes?.length" :rows="changes" />
    <OsFacts :rows="facts" />
    <OsNotice v-if="!ready" kind="bad">
      {{ $t('hcm.role.unavailable') }}
    </OsNotice>

    <div class="role-impact-actions">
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

<style scoped>
.role-impact {
  display: grid;
  gap: var(--os-s4);
  font-size: var(--os-t-md);
  line-height: var(--os-lh);
  color: var(--os-ink);
}

.role-impact h2 {
  margin: 0;
  font-size: var(--os-t-lg);
  font-weight: var(--os-w-bold);
}

.role-impact p {
  margin: 0;
  color: var(--os-ink-2);
  overflow-wrap: anywhere;
}

.role-impact-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
}
</style>
