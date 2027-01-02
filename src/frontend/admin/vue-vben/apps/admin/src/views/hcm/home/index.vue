<script lang="ts" setup>
// 当前会话工作台。管理员和普通成员使用同一页面，入口按授权结果展示。
import { computed } from 'vue';

import { $t } from '@vben/locales';
import { useAccessStore, useUserStore } from '@vben/stores';
import { findMenuByPath } from '@vben/utils';

import { OsCard, OsFacts, OsPage } from '#/components/os';
import PlainLink from '#/views/app/workbench/today/plain-link.vue';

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

// 有账套名称时列一行，没有就不占位置。
const book = computed(() =>
  scope.value.bookName
    ? [{ key: 'book', label: $t('hcm.home.book'), value: scope.value.bookName }]
    : [],
);
</script>

<template>
  <OsPage :title="user.userInfo?.realname || user.userInfo?.username || ''">
    <OsCard :title="$t('hcm.home.title')">
      <OsFacts v-if="book.length > 0" :rows="book" />
      <PlainLink v-if="scope.showRoles" to="/hcm/roles">
        {{ $t('hcm.home.roles') }}
      </PlainLink>
      <!-- 没有管理入口时说明原因和找谁。 -->
      <p v-else class="home-status" role="status">
        {{ $t(scope.statusKey) }}
      </p>
    </OsCard>
    <PersonalScopes :key="user.userInfo?.id" />
  </OsPage>
</template>
<style scoped>
.home-status {
  max-width: 60ch;
  margin: 0;
  color: var(--os-ink-2);
}
</style>
