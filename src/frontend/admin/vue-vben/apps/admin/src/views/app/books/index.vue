<script setup lang="ts">
// 待选状态与已选后的切换入口共用同一目录，候选严格绑定本次登录。
import { Page } from '@vben/common-ui';
import { useI18n } from '@vben/locales';

import { Alert, Button, Modal, Tag } from 'ant-design-vue';

import { useAuthStore } from '#/stores';

import { bookSummary } from './book-summary';
// 本页与工作台共用选账状态。
import Booking from './booking.vue';
import { bookMessages } from './messages';
import { useBooks } from './use-books';

defineOptions({ name: 'EnterpriseBooks' });
const { t, locale } = useI18n({ messages: bookMessages, useScope: 'local' });
const auth = useAuthStore();
const { enabled, session } = useBooks();

// 首选直接进入，已有选择时须确认放弃未保存内容。
function enter(id: string, name?: string) {
  if (!session.state.bookId) return session.select(id);
  Modal.confirm({
    title: t('changeRange'),
    content: t('switchWarning', { name }),
    okText: t('confirmSwitch'),
    cancelText: t('cancel'),
    onOk: () => session.select(id),
  });
}
</script>
<template>
  <!-- 菜单能力在当前会话中生效后才呈现选账页。 -->
  <Page auto-content-height>
    <section
      v-if="enabled"
      class="bg-card mx-auto w-full max-w-4xl rounded-lg p-6"
      data-testid="book-page"
    >
      <!-- 待选与受限状态均可重新核验，也可直接退出。 -->
      <header class="flex flex-wrap items-center gap-3">
        <h2 class="mr-auto text-lg font-semibold">
          {{ t(session.state.mode === 'ready' ? 'title' : 'choose') }}
        </h2>
        <Button
          data-testid="book-refresh"
          :disabled="session.busy || Boolean(session.review)"
          @click="session.load()"
        >
          {{ t('refresh') }}
        </Button>
        <!-- 无法进入业务时仍可退出当前登录。 -->
        <Button
          data-testid="book-logout"
          :disabled="session.busy"
          @click="auth.logout(false)"
        >
          {{ t('exit') }}
        </Button>
      </header>
      <!-- 识别开账成功与随后读取失败，避免重复开账。 -->
      <Alert
        v-if="session.created"
        class="mt-4"
        type="success"
        data-testid="book-issued"
        :message="t('created', { name: session.created.name })"
        show-icon
      />
      <!-- 网络和授权错误与正常受限状态分开。 -->
      <Alert
        v-if="session.issue"
        class="mt-4"
        type="error"
        data-testid="book-error"
        :message="t(session.issue)"
        show-icon
      />
      <!-- 加载期间不提前判定没有可用账套。 -->
      <p
        v-if="session.busy"
        class="text-muted-foreground mt-4 text-sm"
        role="status"
      >
        {{ t('loading') }}
      </p>
      <!-- 无候选时不显示未获权的组织资料。 -->
      <Alert
        v-else-if="!session.issue && session.state.mode === 'limited'"
        class="mt-4"
        type="warning"
        data-testid="book-limited"
        :message="t('limited')"
        show-icon
      />
      <!-- 当前已选项可回到工作台。进入其他账套会整体重建菜单。 -->
      <template v-if="session.items.length > 0">
        <p
          v-if="session.state.mode === 'select'"
          class="text-muted-foreground my-4 text-sm"
          data-testid="book-pending"
        >
          {{ t('prompt') }}
        </p>
        <p v-else class="text-muted-foreground my-4 text-sm">
          {{ t('ready') }}
        </p>
        <!-- 同名候选按可见组织范围区分。 -->
        <ul class="divide-y" :aria-label="t('details')">
          <li
            v-for="item in session.items"
            :key="item.id"
            class="flex flex-wrap items-center gap-4 py-4"
          >
            <div class="mr-auto min-w-0 flex-1 break-words">
              <h3 class="break-words font-medium">{{ item.name }}</h3>
              <div class="text-muted-foreground text-sm">
                {{ bookSummary(item, locale) }} ·
                {{
                  t(
                    item.enterpriseManagement && item.admin
                      ? 'enterprise'
                      : item.admin
                        ? 'admin'
                        : 'standard',
                  )
                }}
              </div>
            </div>
            <!-- 只有服务器仍认可当前选择时才显示已选标记。 -->
            <template v-if="session.state.bookId === item.id">
              <Tag color="green" data-testid="book-current">
                {{ t('current') }}
              </Tag>
              <RouterLink
                class="text-primary"
                data-testid="book-workspace"
                to="/app/workbench"
              >
                {{ t('workspace') }}
              </RouterLink>
            </template>
            <!-- 选账由后端再次复核。 -->
            <Button
              v-else-if="item.id"
              :data-testid="`book-${item.id}`"
              :disabled="session.busy || Boolean(session.review)"
              @click="enter(item.id, item.name)"
            >
              {{ t(session.state.bookId ? 'switch' : 'select') }}
            </Button>
          </li>
        </ul>
      </template>
      <!-- 没有有效核准组合时不提供开账动作。 -->
      <Booking v-if="session.openings.length > 0" :session="session" />
    </section>
  </Page>
</template>
