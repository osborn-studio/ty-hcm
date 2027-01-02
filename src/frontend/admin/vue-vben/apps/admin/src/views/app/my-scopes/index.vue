<script setup lang="ts">
// 我的授权范围：有人事待办的人首页换成了今日，从「更多」进来看自己能管哪些数据。
import { computed } from 'vue';

import { useAccessStore, useUserStore } from '@vben/stores';

import { Button } from 'ant-design-vue';

import { OsNotice, OsPage } from '#/components/os';
import { $t } from '#/locales';
import PersonalScopes from '#/views/hcm/home/personal-scopes.vue';

import { useBooks } from '../books/use-books';

defineOptions({ name: 'MyScopes' });

const access = useAccessStore();
const user = useUserStore();
const { session } = useBooks();
const current = computed(() =>
  session.items.find((row) => row.id === session.state.bookId),
);
// 账套核对好了才查范围，和工作台的判断一样。
const ready = computed(
  () =>
    Boolean(current.value && !session.busy) &&
    !access.accessCodes.includes('hcm:books:required'),
);
let asked = false; // 被拒后已经核对过一次账套

// 权限变了先核对账套，账套也被收回时会转去选账套。连续被拒不反复核对。
function recheck() {
  if (asked) return;
  asked = true;
  void session.load(true);
}
</script>
<template>
  <OsPage
    :description="user.userInfo?.realname || user.userInfo?.username"
    :title="$t('osShell.pages.scopes')"
  >
    <OsNotice v-if="session.issue" kind="bad">
      {{ $t('hcm.personal.failed') }}
      <template #action>
        <Button
          size="small"
          data-testid="my-scopes-retry"
          @click="session.load(true)"
        >
          {{ $t('hcm.personal.refresh') }}
        </Button>
      </template>
    </OsNotice>
    <!-- 页面标题已经写了是什么，卡片标题写是哪个账套的。 -->
    <PersonalScopes
      v-else-if="ready"
      :book-id="current?.id"
      :heading="current?.name"
      @checked="asked = false"
      @lost="recheck"
    />
    <p v-else class="m-0" role="status">{{ $t('hcm.personal.loading') }}</p>
  </OsPage>
</template>
