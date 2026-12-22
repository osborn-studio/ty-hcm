<script setup lang="ts">
// 核对本次实际递交的账号资料。只列显式业务字段，禁止渲染请求体或口令。
import type { Row } from '../../../directory/model';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { messages } from './messages';

const props = defineProps<{
  after: Row; // 已冻结请求的资料部分
  before: Row; // 原目录行
  orgs?: Row[]; // 可见组织
  positions?: Row[]; // 可见岗位
  roles: Row[]; // 可见角色
}>();
const { t } = useI18n({ messages, useScope: 'local' });
const labels = {
  realname: 'realname',
  phone: 'phone',
  email: 'email',
  description: 'notes',
  orgUnitIds: 'organizations',
  positionIds: 'positions',
  primaryPositionId: 'primary',
  roleIds: 'generalRoles',
};
type Field = keyof typeof labels;

// 名称仅从当前授权目录解析，不显示未授权的内部编号。
function text(field: Field, row: Row) {
  const value = row[field];
  if (typeof value === 'string') return value || '—';
  const options = {
    orgUnitIds: props.orgs,
    positionIds: props.positions,
    primaryPositionId: props.positions,
    roleIds: props.roles,
  };
  if (!(field in options)) return '—';
  const ids = new Set(Array.isArray(value) ? value : [value]);
  return (
    options[field as keyof typeof options]
      ?.filter((item) => item.id && ids.has(item.id))
      .map((item) => item.name)
      .join('、') || '—'
  );
}
const changes = computed(() =>
  Object.keys(labels).flatMap((key) => {
    const field = key as Field;
    if (!Object.hasOwn(props.after, field)) return [];
    return [
      {
        field,
        label: t(labels[field]),
        before: text(field, props.before),
        after: text(field, props.after),
      },
    ];
  }),
);
</script>
<template>
  <dl
    v-if="changes.length > 0"
    class="space-y-2 rounded-lg border p-4"
    data-testid="user-differences"
  >
    <div v-for="item in changes" :key="item.field">
      <dt class="text-muted-foreground text-xs">{{ item.label }}</dt>
      <dd class="break-words">{{ item.before }} → {{ item.after }}</dd>
    </div>
  </dl>
</template>
