<script setup lang="ts">
// 整合版本人工作台沿用原来的授权范围查询，管理动作从已获权的目录进入。
import { computed } from 'vue';

import { Page } from '@vben/common-ui';
import { useI18n } from '@vben/locales';
import { useAccessStore, useUserStore } from '@vben/stores';
import { findMenuByPath } from '@vben/utils';

import PersonalScopes from '#/views/hcm/home/personal-scopes.vue';

import MyAccess from '../access/my-access.vue';
import { settingsEntry } from '../books/book-summary';
import { useBooks } from '../books/use-books';
import WorkflowDesk from '../workflow/workflow-desk.vue';

defineOptions({ name: 'WorkspaceHome' });
const { t } = useI18n({
  useScope: 'local',
  messages: {
    'zh-CN': {
      users: '用户管理',
      roles: '角色管理',
      books: '系统设置 · 业务账套',
      current: '当前账套',
      retry: '无法核对当前账套，请返回账套管理刷新。',
      unavailable: '本账套未开放用户与角色管理，其他可办事项请查看当前菜单。',
    },
    'en-US': {
      users: 'Users',
      roles: 'Roles',
      books: 'System settings · Business books',
      current: 'Current book',
      retry: 'Cannot verify your book. Return to Books to refresh.',
      unavailable:
        'User and role administration are unavailable in this book. Check the menu for available actions.',
    },
  },
});
const user = useUserStore();
const access = useAccessStore();
// 已选账套按当前会话回读，旧版工作台不需要账套服务。
const { enabled, session } = useBooks();
const current = computed(() =>
  session.items.find((row) => row.id === session.state.bookId),
);
const ready = computed(() => !enabled.value || Boolean(current.value));
const showBooks = computed(
  () =>
    enabled.value &&
    settingsEntry(current.value, session.openings?.length ?? 0),
);
const shortcuts = [
  { path: '/app/opm/user/list', code: 'directory:user:read', label: 'users' },
  { path: '/app/permission/role', code: 'directory:role:read', label: 'roles' },
];
const links = computed(() =>
  shortcuts.filter(
    (s) =>
      access.accessCodes.includes(s.code) &&
      findMenuByPath(access.accessMenus, s.path),
  ),
);
</script>
<template>
  <Page auto-content-height>
    <section class="bg-card rounded-lg p-6" data-testid="workspace">
      <h2 class="mb-3 text-lg font-semibold">
        {{ user.userInfo?.realname || user.userInfo?.username }}
      </h2>
      <!-- 在权限与菜单同时开放时展示选账入口。 -->
      <div v-if="enabled" class="mb-4 flex flex-wrap items-center gap-4">
        <span v-if="current" data-testid="workbench-book">
          {{ t('current') }} · {{ current.name }}
        </span>
        <span v-if="session.issue" class="text-destructive">{{
          t('retry')
        }}</span>
        <RouterLink
          v-if="showBooks"
          class="text-primary"
          data-testid="shortcut-books"
          to="/app/books"
        >
          {{ t('books') }}
        </RouterLink>
      </div>
      <div v-if="ready" class="mb-4 flex gap-4">
        <RouterLink
          v-for="item in links"
          :key="item.path"
          :to="item.path"
          class="text-primary"
          :data-testid="`shortcut-${item.label}`"
        >
          {{ t(item.label) }}
        </RouterLink>
        <span
          v-if="links.length === 0"
          class="text-muted-foreground"
          data-testid="no-access"
        >
          {{ t('unavailable') }}
        </span>
      </div>
      <!-- 实际访问不读取模拟身份，切账与失权清除旧执行结果和范围。 -->
      <WorkflowDesk
        v-if="
          enabled &&
          current?.id &&
          !access.accessCodes.includes('hcm:books:required')
        "
        :key="`work:${user.userInfo?.id}:${current.id}`"
        :book-id="current.id"
      />
      <MyAccess
        v-if="
          enabled &&
          current &&
          !access.accessCodes.includes('hcm:books:required')
        "
        :key="`cases:${user.userInfo?.id}:${current.id}`"
        @lost="session.load()"
      />
      <PersonalScopes
        v-if="ready"
        :key="`${user.userInfo?.id}:${current?.id}`"
      />
    </section>
  </Page>
</template>
