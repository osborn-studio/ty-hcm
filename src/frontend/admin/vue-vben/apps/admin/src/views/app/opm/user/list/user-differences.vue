<script setup lang="ts">
// 核对本次实际递交的账号资料。只列显式业务字段，禁止渲染请求体或口令。
import type { Row } from '../../../directory/model';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { OsChange } from '#/components/os';

import { fieldText } from '../../../directory/draft-rows';
import { useWords } from '../../../directory/words';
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
const w = useWords();

// 名称仅从当前授权目录解析，不显示未授权的内部编号。
function text(field: Field, row: Row) {
  const { orgs: org, positions: position, roles: role } = props;
  return fieldText(field, row, { options: { org, position, role }, t: w });
}
// 只列本次请求带上的项目，口令不在清单里。
const changes = computed(() =>
  Object.keys(labels).flatMap((key) => {
    const field = key as Field;
    if (!Object.hasOwn(props.after, field)) return [];
    return [
      {
        label: t(labels[field]),
        before: text(field, props.before),
        after: text(field, props.after),
      },
    ];
  }),
);
</script>
<template>
  <OsChange
    v-if="changes.length > 0"
    data-testid="user-differences"
    :keep="w('user.keep')"
    :rows="changes"
  />
</template>
