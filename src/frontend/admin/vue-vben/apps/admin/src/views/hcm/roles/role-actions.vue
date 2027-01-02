<script lang="ts" setup>
// 一个角色能办的动作。表格和手机清单共用，预设和归档角色只写说明。
import type { RoleAction } from './role-form';

import type { HcmRole } from '#/api';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { eligible } from '../allocations/scope-form';
import { availableActions } from './role-form';

const props = defineProps<{
  /** 当前能否管理角色。 */
  canManage: boolean;
  /** 列表里的这一行。 */
  row: HcmRole;
}>();
const emit = defineEmits<{
  /** 打开编辑、启停或归档。 */
  edit: [action: RoleAction];
  /** 打开数据上限。 */
  limit: [];
}>();

const actions = computed(() =>
  availableActions(props.row.kind, props.row.state, props.canManage),
);
// 没有动作时说明原因，预设角色写受保护，其余写只读。
const reason = computed(() => {
  if (props.row.kind === 'PRESET') return $t('hcm.role.protected');
  return actions.value.length === 0 ? $t('hcm.role.readonly') : '';
});
</script>

<template>
  <div class="role-actions">
    <a-button
      v-if="canManage && eligible(row)"
      type="link"
      size="small"
      :data-limit="row.name"
      @click="emit('limit')"
    >
      {{ $t('hcm.scope.limit') }}
    </a-button>
    <span v-if="reason">{{ reason }}</span>
    <a-button
      v-for="action in actions"
      :key="action"
      size="small"
      type="link"
      @click="emit('edit', action)"
    >
      {{ $t(`hcm.action.${action}`) }}
    </a-button>
  </div>
</template>

<style scoped>
.role-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 0 var(--os-s1);
  align-items: center;
  justify-content: center;

  /* 手机上靠左排，和上面的说明对齐。 */
  @media (width <= 760px) {
    justify-content: flex-start;
    min-height: var(--os-ctl);
  }
}

.role-actions span {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

/* 每个动作都要够手指点。 */
.role-actions :deep(.ant-btn) {
  @media (width <= 760px) {
    min-height: var(--os-ctl);
    padding-inline: 0 var(--os-s4);
  }
}
</style>
