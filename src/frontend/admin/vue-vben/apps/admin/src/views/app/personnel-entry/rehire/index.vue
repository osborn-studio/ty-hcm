<script setup lang="ts">
// 从已离职行跳转后消费一次性上下文，不保留原始明细。
import type { Directory } from '../issue-schema';
import type { Former } from './binding';

import { onMounted, shallowRef } from 'vue';
import { useRouter } from 'vue-router';

import { notification } from 'ant-design-vue';

import { personnelPaging, usePersonnel } from '#/api';
import { takeDaily } from '#/views/app/personnel/roster-context';

import { t } from '../intake/labels';
import IssueDrawer from '../issue-drawer.vue';
import { readFormer } from './binding';

const props = defineProps<{ directory: Directory; rowKey: string }>();
const emit = defineEmits<{ done: [id?: string] }>();
const router = useRouter();
const former = shallowRef<Former>(); // 仅限获准复用的旧资料
const { roster } = usePersonnel(() => {
  former.value = undefined;
});

// 直接返回花名册，不把已消费的定位留在历史记录中。
function back() {
  void router.replace({ name: 'PersonnelRoster' });
}

// 提交后回到入职列表，代录按原列表入口接续。
async function done(id?: string) {
  await router.replace({ name: 'PersonnelEntry' });
  emit('done', id);
}

// 找不到原定位时不打开空白员工发起表单。
onMounted(async () => {
  const query = takeDaily('rehire', props.rowKey);
  try {
    const paging = personnelPaging({}, 'size');
    const current = await readFormer(roster, query, {
      page: paging.page,
      size: paging.size ?? 20,
    });
    if (!current.employmentNo)
      throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
    former.value = current;
  } catch {
    notification.error({ message: t('chooseAgain') });
    back();
  }
});
</script>
<template>
  <IssueDrawer
    v-if="former"
    :row="{}"
    :edit="false"
    :directory="directory"
    :former="former"
    @close="back"
    @done="done"
  />
</template>
