<script setup lang="ts">
// 用户管理。所有操作以服务端当前账号详情及管理范围为准。
import type { VbenFormProps } from '@vben/common-ui';

import type { AccountAction } from './account-form';

import type { VxeGridProps } from '#/adapter/vxe-table';
import type { HcmAccount } from '#/api';

import {
  computed,
  onBeforeUnmount,
  onMounted,
  reactive,
  ref,
  watch,
} from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';
import { useAccessStore, useUserStore } from '@vben/stores';

import { useMediaQuery } from '@vueuse/core';
import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { PaginationQuery, useHcmAccounts, useHcmRoles } from '#/api';
import { OsNotice, OsPage, OsState, OsStatus } from '#/components/os';
import { useAuthStore } from '#/stores/authentication.store';

import ScopeEditor from '../allocations/scope-editor.vue';
import { selectable } from '../allocations/scope-form';
import { joinNames } from '../allocations/show';
import { currentDenial, remainingAccess } from '../roles/role-access';
import { latestPage } from '../roles/role-session';
import { tableLayout } from '../roles/table-layout';
import AccountFlow from './account-flow.vue';
import { availableActions, directActions } from './account-form';
import { normalizeFilter } from './account-session';
import AccountSummary from './account-summary.vue';
import AdminCoverage from './admin-coverage.vue';

defineOptions({ name: 'HcmAccounts' });

const access = useAccessStore();
const user = useUserStore();
const owner = user.userInfo;
const auth = useAuthStore();
const coverageVersion = ref(0);
const { list, detail } = useHcmAccounts();
const roles = useHcmRoles();
const canRead = computed(() => access.accessCodes.includes('hcm:account:read'));
const canManage = computed(
  () => canRead.value && access.accessCodes.includes('hcm:account:manage'),
);
const failure = ref('');
const pages = latestPage<HcmAccount>();
const selected = ref<HcmAccount>();
const editing = ref<AccountAction>();
// 数据权限办理与账号编辑互斥。
const assigning = ref(false);
const options = reactive<{ label: string; value: number }[]>([]);
let active = true;
let detailId = 0;
let roleId = 0;

/** 角色选项直接搜索本企业目录，不限制为四个预设角色。 */
async function searchRoles(query: string) {
  if (!canRead.value || !access.accessCodes.includes('hcm:role:read')) return;
  const current = ++roleId;
  try {
    const data = await roles.list.mutateAsync(
      new PaginationQuery({
        formValues: { query },
        paging: { page: 1, pageSize: 100 },
      }),
    );
    if (!active || !canRead.value || current !== roleId) return;
    const rows = (data.items ?? []).flatMap(({ name, id }) =>
      name && id ? [{ label: name, value: id }] : [],
    );
    options.splice(0, options.length, ...rows);
  } catch (error) {
    if (!active || current !== roleId) return;
    options.splice(0);
    if (denied(error)) return;
    failure.value = 'loadFailed';
  }
}

const formOptions: VbenFormProps = {
  schema: [
    {
      component: 'Input',
      fieldName: 'query',
      label: $t('hcm.account.username'),
      componentProps: {
        allowClear: true,
        placeholder: $t('hcm.account.search'),
      },
    },
    {
      component: 'Select',
      fieldName: 'status',
      label: $t('hcm.account.status'),
      componentProps: {
        allowClear: true,
        options: ['NORMAL', 'DISABLED'].map((value) => ({
          label: $t(`hcm.account.state.${value}`),
          value,
        })),
      },
    },
    {
      component: 'Select',
      fieldName: 'roleId',
      label: $t('hcm.account.roles'),
      componentProps: {
        allowClear: true,
        filterOption: false,
        onSearch: searchRoles,
        options,
        showSearch: true,
      },
    },
  ],
  showCollapseButton: false,
  submitOnEnter: true,
};

/** 只接受本页最近一次获权的分页请求。 */
async function queryPage(
  page: number,
  pageSize: number,
  form: Record<string, unknown>,
) {
  const seq = pages.begin();
  const empty = { items: [], total: '0' };
  if (!active || !canRead.value) return empty;
  try {
    const data = await list.mutateAsync({
      ...normalizeFilter(form),
      page,
      pageSize,
    });
    if (!active || !canRead.value) return empty;
    if (pages.current(seq)) failure.value = '';
    return pages.accept(seq, {
      items: data.items ?? [],
      total: data.total ?? '0',
    });
  } catch (error) {
    if (pages.current(seq) && !denied(error)) failure.value = 'loadFailed';
    return pages.accept(seq, empty);
  }
}

// 手机宽度和样式表用同一个界线。
const isPhone = useMediaQuery('(max-width: 760px)');

// 电脑上每项一列。
const wideColumns: VxeGridProps<HcmAccount>['columns'] = [
  {
    title: $t('hcm.account.username'),
    field: 'username',
    minWidth: 130,
    align: 'left',
  },
  {
    title: $t('hcm.account.realname'),
    field: 'realname',
    minWidth: 100,
    align: 'left',
  },
  {
    title: $t('hcm.account.status'),
    field: 'status',
    width: 106,
    slots: { default: 'status' },
  },
  // 人员和角色都可能没有，由插槽写明。
  {
    title: $t('hcm.account.personKey'),
    field: 'personKey',
    minWidth: 110,
    slots: { default: 'person' },
  },
  {
    title: $t('hcm.account.roles'),
    field: 'roles',
    minWidth: 142,
    slots: { default: 'roles' },
  },
  {
    title: $t('hcm.role.actions'),
    fixed: 'right',
    width: 122,
    slots: { default: 'actions' },
  },
];

const gridOptions: VxeGridProps<HcmAccount> = {
  ...tableLayout(isPhone.value, wideColumns, 'username'),
  rowConfig: { keyField: 'id', isHover: true },
  pagerConfig: { pageSize: 20, pageSizes: [10, 20, 50, 100] },
  proxyConfig: {
    ajax: {
      query: ({ page }, values) =>
        queryPage(page.currentPage, page.pageSize, values),
    },
  },
};
const [Grid, gridApi] = useVbenVxeGrid({ formOptions, gridOptions });
// 转屏或改变窗口宽度时跟着换。
watch(isPhone, (phone) =>
  gridApi.setGridOptions(tableLayout(phone, wideColumns, 'username')),
);
const [Drawer, drawer] = useVbenDrawer({
  closeOnClickModal: false,
  footer: false,
  onOpenChange(open) {
    if (!open) clearDetail();
  },
});

/** 取消、收权及卸载均使在途详情失效。 */
function clearDetail() {
  assigning.value = false;
  detailId++;
  editing.value = undefined;
  selected.value = undefined;
}

/** 管理范围撤回时清空同一会话下账号及角色入口。 */
function revoke(code = 0) {
  if (currentDenial(code, owner, user.userInfo) && owner) {
    const next = remainingAccess(access.accessCodes, access.accessMenus);
    access.setAccessCodes(next.codes);
    access.setAccessMenus(next.menus);
    user.setUserInfo({
      ...owner,
      homePath: '/hcm/home',
      managementBookName: '',
      managementState: '',
    });
  }
  clearDetail();
  roleId++;
  options.splice(0);
  pages.clear();
  failure.value = 'access';
  drawer.close();
  void gridApi.grid?.remove();
}

/** 详情消失不影响其他账号。 */
function denied(error: unknown) {
  const code = Number((error as { code?: number })?.code);
  if (code === 401 || code === 403) {
    revoke(code);
    return true;
  }
  return false;
}

/** 每次打开或保存都重新查账号，避免仅信任旧分页内容。 */
async function showDetail(id?: number, open = true) {
  if (!active || !canRead.value || !id) return;
  const request = ++detailId;
  try {
    const row = await detail.mutateAsync(id);
    if (!active || !canRead.value || request !== detailId) return;
    // 保存后的只读核对不重新挂载已关闭的抽屉。
    selected.value = open ? row : undefined;
    editing.value = undefined;
    failure.value = '';
    if (open) drawer.open();
  } catch (error) {
    if (!active || request !== detailId || denied(error)) return;
    failure.value =
      Number((error as { code?: number })?.code) === 404
        ? 'missing'
        : 'loadFailed';
  }
}

/** 行内只提供详情，编辑动作一律从最新详情派生。 */
const actions = computed(() =>
  directActions(
    availableActions(
      selected.value?.status,
      !!selected.value?.personKey,
      canManage.value,
    ),
    access.accessCodes,
  ),
);
/** 成员角色的配置只能来自当前获权详情。 */
function edit(action: AccountAction) {
  if (!canManage.value || failure.value) return;
  if (action === 'CREATE') clearDetail();
  else if (!actions.value.includes(action)) return;
  editing.value = action;
  drawer.open();
}

// 本人交接成功或本人身份已变更，旧会话不能再回查受限资料。
async function released() {
  drawer.close();
  clearDetail();
  await auth.logout(false);
}
// 账号关联和管理授权使用不同的会话失效规则。
async function accountSaved(id: number) {
  if (id === Number(owner?.id)) return released();
  await saved(id);
}
/** 回查成功写入的对象，再复查原页，不将页码重置到第一页。 */
async function saved(id: number) {
  drawer.close();
  clearDetail();
  notification.success({ message: $t('hcm.account.saved') });
  coverageVersion.value++;
  await showDetail(id, false);
  if (active && canRead.value) await gridApi.query();
}

/** 未获权不得自行重新打开管理入口。 */
function retry() {
  failure.value = '';
  void searchRoles('');
  void gridApi.query();
}

watch(canRead, (ok) => {
  if (!ok) revoke();
});
watch(canManage, (ok) => {
  if (!ok) drawer.close();
});
onMounted(() => void searchRoles(''));
onBeforeUnmount(() => {
  active = false;
  clearDetail();
  pages.clear();
  options.splice(0);
});
</script>
<template>
  <OsPage :title="$t('hcm.account.title')">
    <template v-if="canManage && !failure" #actions>
      <a-button type="primary" data-account="create" @click="edit('CREATE')">
        {{ $t('hcm.account.action.CREATE') }}
      </a-button>
    </template>

    <!-- 没有权限、列表没读到、单个账号不在了，三种说法分开。 -->
    <OsState
      v-if="failure === 'access' || !canRead"
      kind="denied"
      :title="$t('hcm.account.access')"
    />
    <OsState
      v-else-if="failure === 'loadFailed'"
      kind="failed"
      :title="$t('hcm.account.heading')"
      @retry="retry"
    />
    <OsNotice v-else-if="failure" kind="bad">
      {{ $t(`hcm.account.${failure}`) }}
      <template #action>
        <a-button size="small" @click="retry">
          {{ $t('hcm.account.refresh') }}
        </a-button>
      </template>
    </OsNotice>
    <AdminCoverage
      v-if="canManage && !failure"
      :key="coverageVersion"
      @denied="revoke(403)"
    />
    <Grid v-show="canRead && !failure" :table-title="$t('hcm.account.heading')">
      <template #status="{ row }">
        <OsStatus :kind="row.status === 'NORMAL' ? 'good' : 'note'">
          {{ $t(`hcm.account.state.${row.status}`) }}
        </OsStatus>
      </template>
      <template #person="{ row }">
        {{ row.personKey || $t('hcm.account.unbound') }}
      </template>
      <template #roles="{ row }">
        {{ joinNames(row.roles ?? []) || $t('hcm.account.noRoles') }}
      </template>
      <template #actions="{ row }">
        <a-button
          type="link"
          size="small"
          data-account="detail"
          @click="showDetail(row.id)"
        >
          {{ $t('hcm.account.details') }}
        </a-button>
      </template>
      <!-- 手机上一行写全：姓名和状态、登录账号和人员、角色，再是动作。 -->
      <template #card="{ row }">
        <div class="account-card">
          <p class="account-card-name">
            <strong>{{ row.realname || row.username }}</strong>
            <OsStatus :kind="row.status === 'NORMAL' ? 'good' : 'note'">
              {{ $t(`hcm.account.state.${row.status}`) }}
            </OsStatus>
          </p>
          <p>
            {{ row.username }} ·
            {{ row.personKey || $t('hcm.account.unbound') }}
          </p>
          <p>
            {{ $t('hcm.account.roles') }}
            {{ joinNames(row.roles ?? []) || $t('hcm.account.noRoles') }}
          </p>
          <a-button
            class="account-card-open"
            type="link"
            data-account="detail"
            @click="showDetail(row.id)"
          >
            {{ $t('hcm.account.details') }}
          </a-button>
        </div>
      </template>
    </Grid>
    <Drawer
      class="w-full sm:w-[480px]"
      :title="
        assigning
          ? $t('hcm.scope.assign')
          : editing
            ? $t(`hcm.account.action.${editing}`)
            : $t('hcm.account.detailTitle')
      "
    >
      <ScopeEditor
        v-if="assigning && selected && canManage"
        :account="selected"
        @cancel="assigning = false"
        @saved="saved(selected.id!)"
      />
      <AccountFlow
        v-else-if="editing && canManage"
        :key="editing"
        :action="editing"
        :row="selected"
        @saved="accountSaved"
        @denied="revoke"
        @cancel="drawer.close()"
      />
      <template v-else-if="selected && canRead">
        <AccountSummary :row="selected" />
        <AdminCoverage
          v-if="canManage && selected.id && selected.status === 'NORMAL'"
          :key="selected.id"
          :user-id="selected.id"
          @saved="saved(selected.id)"
          @released="released"
          @denied="revoke(403)"
        />
        <div class="account-actions">
          <a-button
            v-if="canManage && selectable(selected)"
            data-account="assign"
            type="primary"
            @click="assigning = true"
          >
            {{ $t('hcm.scope.assign') }}
          </a-button>
          <a-button
            v-for="action in actions"
            :key="action"
            :data-account="action"
            @click="edit(action)"
          >
            {{ $t(`hcm.account.action.${action}`) }}
          </a-button>
        </div>
      </template>
    </Drawer>
  </OsPage>
</template>

<style scoped>
.account-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
  margin-top: var(--os-s5);
}

.account-card {
  display: grid;
  gap: 2px;
  padding: var(--os-s2) 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
  white-space: normal;
}

.account-card p {
  margin: 0;
  overflow-wrap: anywhere;
}

.account-card p.account-card-name {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s1) var(--os-s3);
  align-items: center;
  font-size: var(--os-t-md);
  color: var(--os-ink);
}

/* 手机上的动作要够手指点。 */
.account-card-open {
  justify-self: start;
  min-height: var(--os-ctl);
  padding-inline: 0 var(--os-s4);
}
</style>
