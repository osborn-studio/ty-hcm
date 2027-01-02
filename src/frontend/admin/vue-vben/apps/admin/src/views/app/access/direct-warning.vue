<script setup lang="ts">
// 撤销或拒绝之前先写清影响：停掉什么、还剩哪些来源、之后能不能撤回。只说明，不拦截。
import type { AccessPanel } from '#/api/composables/enterprise-access';

import { computed } from 'vue';

import { $t, useI18n } from '@vben/locales';

import { OsNotice } from '#/components/os';

import { otherOrigins } from './display';
import { messages } from './messages';

const props = defineProps<{
  /** 正在办理的是拒绝还是撤销。 */
  action: 'DENY' | 'REVOKE';
  /** 撤销是否约在以后。 */
  later?: boolean;
  panel: AccessPanel;
  /** 被撤销的原记录，或准备拒绝的事项和范围。 */
  target: {
    effect?: string;
    id?: string;
    itemId?: string;
    itemName?: string;
    objectId?: string;
    objectName?: string;
  };
}>();
const { t, locale } = useI18n({ messages, useScope: 'local' });

// 同一事项和范围的其他来源，角色写角色名，个人授权只写类型。
const sources = computed(() =>
  otherOrigins(props.panel, props.target, props.target.id)
    .map((group) =>
      group.source === 'ROLE'
        ? $t('osAccess.access.origin', {
            name: group.label || t('unavailableName'),
            type: t('ROLE'),
          })
        : t(group.source || 'unknown'),
    )
    .join((locale?.value ?? 'zh-CN') === 'zh-CN' ? '、' : ', '),
);
// 目录里已经没有名称时写明，不留空。
const names = computed(() => ({
  item: props.target.itemName || t('unavailableName'),
  object: props.target.objectName || t('unavailableName'),
}));

/** 撤销允许：说清停掉哪一条，其他来源还在不在。 */
function stopAllow() {
  return [
    $t('osAccess.access.stopAllow', names.value),
    sources.value
      ? $t('osAccess.access.keep', { list: sources.value })
      : $t('osAccess.access.alone'),
  ];
}

/** 新增拒绝：列出会一起失效的来源，并说明以后可以撤销。 */
function block() {
  // 事项和范围没选全时还比不出来源，不提前下结论。
  const { itemId, objectId } = props.target;
  if (!itemId || !objectId)
    return [t('denyNote'), $t('osAccess.access.undoDeny')];
  return [
    t('denyNote'),
    sources.value
      ? $t('osAccess.access.blocks', { list: sources.value })
      : $t('osAccess.access.alone'),
    $t('osAccess.access.undoDeny'),
  ];
}

// 后端撤销后没有恢复入口，预约的撤销也只接受更早的时间，所以写明不能撤回。
const lines = computed(() => {
  if (props.action === 'DENY') return block();
  const deny = props.target.effect === 'DENY';
  return [
    ...(deny ? [$t('osAccess.access.stopDeny', names.value)] : stopAllow()),
    $t(props.later ? 'osAccess.access.finalLater' : 'osAccess.access.final'),
  ];
});
</script>
<template>
  <OsNotice data-testid="direct-warning" kind="note">
    <p v-for="line in lines" :key="line">{{ line }}</p>
  </OsNotice>
</template>
<style scoped>
p {
  margin: 0;
}

p + p {
  margin-top: var(--os-s1);
}
</style>
