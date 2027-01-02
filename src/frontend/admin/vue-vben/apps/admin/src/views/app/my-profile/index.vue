<script setup lang="ts">
// 本人基本资料只按当前登录读取，页面不提供任何查看他人的条件。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import { computed, onMounted, ref } from 'vue';

import { $t } from '@vben/locales';

import { personnelFailure, usePersonnel } from '#/api';
import { OsCard, OsFacts, OsPage, OsState } from '#/components/os';
import { PersonnelState } from '#/views/app/personnel/shared';

import { jobRows } from './rows';

defineOptions({ name: 'MyProfile' });

const profile =
  ref<PersonnelResult<PersonnelGroups['self']['ReadMyProfile']>>(); // 本次读到的资料
const busy = ref(false); // 正在读取
const failure = ref(''); // 已转成业务文案的失败原因

// 登录、选账或权限变化时先撤下资料，由本人重新读取。
const { self } = usePersonnel(() => {
  profile.value = undefined;
  failure.value = $t('myProfile.expired');
});

const jobs = computed(() => profile.value?.jobs ?? []);
const state = computed(() => {
  if (busy.value) return 'loading';
  // 读取失败和没有档案分开显示。
  if (failure.value || !profile.value) return 'failed';
  return profile.value.linked ? 'ready' : 'empty';
});

// 迟到的响应由公共入口按代次作废，不会覆盖清理后的页面。
async function load() {
  busy.value = true;
  failure.value = '';
  try {
    profile.value = await self.ReadMyProfile({});
  } catch (error) {
    const code = personnelFailure(error);
    profile.value = undefined;
    // 待入职账号有单独说明，其余失败都允许重试。
    if (code !== 'cancelled')
      failure.value = $t(
        code === 403 ? 'myProfile.denied' : 'personnel.failed',
      );
  } finally {
    busy.value = false;
  }
}

onMounted(load);
</script>

<template>
  <OsPage :title="$t('osShell.pages.myProfile')">
    <PersonnelState
      :state="state"
      :message="failure"
      :empty-text="$t('myProfile.unlinked')"
      @retry="load"
    >
      <!-- 第一张写是谁、内容有误找谁改。 -->
      <OsCard :title="profile?.name ?? ''">
        <p class="my-profile-note">{{ $t('myProfile.note') }}</p>
      </OsCard>
      <!-- 在两家公司工作时分开显示，不替本人判断哪家为主。 -->
      <OsCard
        v-for="(job, index) in jobs"
        :key="index"
        :title="job.company ?? ''"
      >
        <OsFacts :rows="jobRows(job)" />
      </OsCard>
      <OsState
        v-if="jobs.length === 0"
        kind="empty"
        :title="$t('myProfile.noJob')"
      />
    </PersonnelState>
  </OsPage>
</template>

<style scoped>
.my-profile-note {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}
</style>
