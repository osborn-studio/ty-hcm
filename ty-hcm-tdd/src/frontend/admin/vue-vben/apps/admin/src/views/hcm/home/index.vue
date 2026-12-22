<script lang="ts" setup>
// 当前会话工作台。管理员和普通成员使用同一页面，入口按授权结果展示。
import { computed } from 'vue';

import { Page } from '@vben/common-ui';
import { $t } from '@vben/locales';
import { useAccessStore, useUserStore } from '@vben/stores';
import { findMenuByPath } from '@vben/utils';

import { resolveScopeView } from './management-scope';
import PersonalScopes from './personal-scopes.vue';

defineOptions({ name: 'HcmHome' });

const access = useAccessStore();
const user = useUserStore();

// 服务端须同时给出导航和功能，角色名称仅供显示。
const granted = computed(
  () =>
    access.accessCodes.includes('hcm:role:read') &&
    !!findMenuByPath(access.accessMenus, '/hcm/roles'),
);

// 管理范围状态只收紧展示，不能授予界面能力。
const scope = computed(() =>
  resolveScopeView(
    user.userInfo?.managementState,
    user.userInfo?.managementBookName,
    granted.value,
  ),
);
</script>

<template>
  <Page auto-content-height>
    <section class="bg-card rounded-lg border p-6 md:p-8">
      <p class="text-muted-foreground text-sm">{{ $t('hcm.home.title') }}</p>
      <h1 class="mb-6 mt-2 text-2xl font-semibold">
        {{ user.userInfo?.realname || user.userInfo?.username }}
      </h1>
      <p v-if="scope.bookName" class="mb-4">
        <span class="text-muted-foreground">{{ $t('hcm.home.book') }}</span>
        <span class="ml-2 font-medium">{{ scope.bookName }}</span>
      </p>
      <RouterLink
        v-if="scope.showRoles"
        to="/hcm/roles"
        class="text-primary inline-flex items-center font-medium hover:underline"
      >
        {{ $t('hcm.home.roles') }}
      </RouterLink>
      <p v-else class="text-muted-foreground" role="status">
        {{ $t(scope.statusKey) }}
      </p>
    </section>
    <PersonalScopes :key="user.userInfo?.id" />
  </Page>
</template>
