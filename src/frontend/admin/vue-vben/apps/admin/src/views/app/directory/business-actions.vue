<script lang="ts" setup>
import type { Resource, Row } from './model';

import type { HcmAccount } from '#/api';
// 整合模式的账号身份、管理覆盖及账套分配入口，复用既有预览与确认表单。
import type { AccountAction } from '#/views/hcm/accounts/account-form';

import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t, useI18n } from '@vben/locales';
import { useAccessStore, useUserStore } from '@vben/stores';

import { Alert, Button, Spin } from 'ant-design-vue';

import { useHcmAccounts } from '#/api';
import { useAuthStore } from '#/stores/authentication.store';
import AccountFlow from '#/views/hcm/accounts/account-flow.vue';
import { availableActions } from '#/views/hcm/accounts/account-form';
import AccountSummary from '#/views/hcm/accounts/account-summary.vue';
import AdminCoverage from '#/views/hcm/accounts/admin-coverage.vue';
import ScopeEditor from '#/views/hcm/allocations/scope-editor.vue';
import { selectable } from '#/views/hcm/allocations/scope-form';

import { businessEntry, suitableRole } from './business';

const props = defineProps<{ resource: Resource; row: Row }>();
const emit = defineEmits<{ saved: [] }>();
const { t } = useI18n({
  useScope: 'local',
  messages: {
    'zh-CN': {
      entry: '身份与授权',
      limit: '业务范围',
      failed: '无法读取该账号的最新状态，请关闭后重新打开。',
    },
    'en-US': {
      entry: 'Access',
      limit: 'Scope',
      failed: 'Cannot read the account. Close and try again.',
    },
  },
});
const access = useAccessStore();
const user = useUserStore();
const auth = useAuthStore();
const { detail } = useHcmAccounts();
const selected = shallowRef<HcmAccount>();
const editing = ref<AccountAction>();
const assigning = ref(false);
const failed = ref(false);
const busy = ref(false);
const role = computed(() =>
  props.resource === 'role' ? suitableRole(props.row) : undefined,
);
const allowed = computed(() =>
  businessEntry(props.resource, access.accessCodes),
);
const title = computed(() => t(props.resource === 'role' ? 'limit' : 'entry'));
const actions = computed(() =>
  availableActions(
    selected.value?.status,
    !!selected.value?.personKey,
    allowed.value,
  ),
);
let sequence = 0;

// 当前行失活或撤权后立即废弃未完成的读取。
function clear() {
  sequence++;
  selected.value = undefined;
  editing.value = undefined;
  assigning.value = false;
  failed.value = false;
  busy.value = false;
}
const [Drawer, drawer] = useVbenDrawer({
  footer: false,
  closeOnClickModal: false,
  onOpenChange(open) {
    if (!open) clear();
  },
});

// 用户摘要每次从管理接口获取，绝不复用列表中的脱敏或旧资料。
async function open() {
  if (!props.row.id || !allowed.value) return;
  clear();
  drawer.open();
  if (role.value) return;
  const current = sequence;
  busy.value = true;
  try {
    const row = await detail.mutateAsync(props.row.id);
    if (current === sequence && allowed.value) selected.value = row;
  } catch {
    if (current === sequence) failed.value = true;
  } finally {
    if (current === sequence) busy.value = false;
  }
}

// 管理人交接或本人身份变化后不保留旧会话。
async function released() {
  drawer.close();
  await auth.logout(false);
}

// 异步返回时仍核对当前管理资格，任何失败均不切换写入路径。
function saved() {
  drawer.close();
  emit('saved');
}

// 原账号变更可能使本会话立即失效。
function changed(id: number) {
  if (id === Number(user.userInfo?.id)) return released();
  saved();
}

watch(allowed, (ok) => {
  if (!ok) drawer.close();
});
onBeforeUnmount(clear);
</script>
<template>
  <Button
    v-if="allowed && (role || resource === 'user')"
    type="link"
    data-testid="business"
    size="small"
    @click="open"
  >
    {{ title }}
  </Button>
  <Drawer class="w-[560px] max-w-full" :title="title">
    <Spin v-if="busy" />
    <Alert v-else-if="failed" :message="t('failed')" type="error" show-icon />
    <ScopeEditor
      v-else-if="role && allowed"
      :role="role"
      @saved="saved"
      @cancel="drawer.close()"
    />
    <template v-else-if="selected && allowed">
      <ScopeEditor
        v-if="assigning"
        :account="selected"
        @saved="saved"
        @cancel="assigning = false"
      />
      <AccountFlow
        v-else-if="editing"
        :key="editing"
        :action="editing"
        :row="selected"
        @saved="changed"
        @denied="saved"
        @cancel="drawer.close()"
      />
      <section v-else data-testid="business-account">
        <AccountSummary :row="selected" />
        <AdminCoverage
          v-if="selected.id && selected.status === 'NORMAL'"
          :user-id="selected.id"
          @saved="saved"
          @released="released"
          @denied="saved"
        />
        <div class="mt-6 flex flex-wrap justify-end gap-2">
          <Button
            v-if="selectable(selected)"
            data-account="assign"
            type="primary"
            @click="assigning = true"
          >
            {{ $t('hcm.scope.assign') }}
          </Button>
          <Button
            v-for="action in actions"
            :key="action"
            :data-account="action"
            :danger="['UNBIND', 'DISABLE'].includes(action)"
            @click="editing = action"
          >
            {{ $t(`hcm.account.action.${action}`) }}
          </Button>
        </div>
      </section>
    </template>
  </Drawer>
</template>
