<script lang="ts" setup>
// 企业角色目录，仅展示授权响应。列表分页由服务端执行。
import type { VbenFormProps } from '@vben/common-ui';

import type { RoleAction } from './role-form';

import type { VxeGridProps } from '#/adapter/vxe-table';
import type { HcmRole } from '#/api';

import { computed, onBeforeUnmount, ref, watch } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';
import { useAccessStore, useUserStore } from '@vben/stores';

import { useMediaQuery } from '@vueuse/core';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { PaginationQuery, useHcmRoles } from '#/api';
import { OsPage, OsState, OsStatus } from '#/components/os';

import ScopeEditor from '../allocations/scope-editor.vue';
import { eligible } from '../allocations/scope-form';
import { currentDenial, remainingAccess } from './role-access';
import RoleActions from './role-actions.vue';
import RoleEditor from './role-editor.vue';
import { availableActions } from './role-form';
import { latestPage } from './role-session';
import { tableLayout } from './table-layout';

defineOptions({ name: 'HcmRoles' });

const access = useAccessStore();
const user = useUserStore();
const original = user.userInfo;
const { list } = useHcmRoles();
const canRead = computed(() => access.accessCodes.includes('hcm:role:read'));
const canManage = computed(
  () => canRead.value && access.accessCodes.includes('hcm:role:manage'),
);
const failure = ref('');
// 角色业务上限与生命周期操作分开。
const limitRole = ref<HcmRole>();
const editing = ref<{ action: RoleAction; row?: HcmRole }>();
const pages = latestPage<HcmRole>();

const formOptions: VbenFormProps = {
  schema: [
    {
      component: 'Input',
      componentProps: { allowClear: true, placeholder: $t('hcm.role.search') },
      fieldName: 'query',
      label: $t('hcm.role.name'),
    },
  ],
  showCollapseButton: false,
  submitOnEnter: true,
};

/** 每次只保留本会话最后发起的分页结果。 */
async function queryPage(input: PaginationQuery) {
  const current = pages.begin();
  const empty = { items: [], total: '0' };
  if (!canRead.value) return empty;
  try {
    const result = await list.mutateAsync(input);
    if (!canRead.value) return empty;
    if (pages.current(current)) failure.value = '';
    return pages.accept(current, {
      items: result.items ?? [],
      total: result.total ?? '0',
    });
  } catch (error) {
    if (!pages.current(current)) return pages.accept(current, empty);
    const code = Number((error as { code?: number })?.code);
    if (code === 401 || code === 403) revoke(code);
    else failure.value = 'hcm.role.loadFailed';
    return pages.accept(current, empty);
  }
}

// 手机宽度和样式表用同一个界线。
const isPhone = useMediaQuery('(max-width: 760px)');

// 电脑上每项一列。
const wideColumns: VxeGridProps<HcmRole>['columns'] = [
  { title: $t('hcm.role.name'), field: 'name', minWidth: 140, align: 'left' },
  {
    title: $t('hcm.role.type'),
    field: 'kind',
    width: 115,
    slots: { default: 'kind' },
  },
  {
    title: $t('hcm.role.status'),
    field: 'state',
    width: 105,
    slots: { default: 'status' },
  },
  {
    title: $t('hcm.role.description'),
    field: 'description',
    minWidth: 210,
    align: 'left',
  },
  { title: $t('hcm.role.code'), field: 'code', minWidth: 155 },
  { title: $t('hcm.role.version'), field: 'version', width: 85 },
  {
    title: $t('hcm.role.actions'),
    fixed: 'right',
    width: 236,
    slots: { default: 'actions' },
  },
];

const gridOptions: VxeGridProps<HcmRole> = {
  ...tableLayout(isPhone.value, wideColumns, 'name'),
  keepSource: true,
  pagerConfig: { pageSize: 20, pageSizes: [10, 20, 50, 100] },
  rowConfig: { isHover: true, keyField: 'id' },
  proxyConfig: {
    ajax: {
      query: ({ page }, formValues) =>
        queryPage(
          new PaginationQuery({
            formValues,
            paging: { page: page.currentPage, pageSize: page.pageSize },
          }),
        ),
    },
  },
};

const [Grid, gridApi] = useVbenVxeGrid({ formOptions, gridOptions });
// 转屏或改变窗口宽度时跟着换。
watch(isPhone, (phone) =>
  gridApi.setGridOptions(tableLayout(phone, wideColumns, 'name')),
);
const [Drawer, drawer] = useVbenDrawer({
  closeOnClickModal: false,
  footer: false,
  onOpenChange(open) {
    if (!open) {
      editing.value = undefined;
      limitRole.value = undefined;
    }
  },
});

// 视图销毁或授权收回时，旧请求不能重新显示成员信息。
function revoke(code = 0) {
  // 403 不提供具体的缺权原因。不能沿用旧账套名或假定是哪一种状态。
  if (currentDenial(code, original, user.userInfo) && original) {
    const next = remainingAccess(access.accessCodes, access.accessMenus);
    access.setAccessCodes(next.codes);
    access.setAccessMenus(next.menus);
    user.setUserInfo({
      ...original,
      homePath: '/hcm/home',
      managementBookName: '',
      managementState: '',
    });
  }
  // 无论访问被拒或单项消失，都清空当前页面。
  pages.clear();
  failure.value = 'hcm.role.denied';
  editing.value = undefined;
  drawer.close();
  void gridApi.grid?.remove();
}

/** 行为入口再次核对当前角色的允许动作。 */
function openLimit(row: HcmRole) {
  if (!canManage.value || !eligible(row) || failure.value) return;
  editing.value = undefined;
  limitRole.value = row;
  drawer.open();
}
/** 打开角色编辑器时不复用上限草稿。 */
function openEditor(action: RoleAction, row?: HcmRole) {
  limitRole.value = undefined;
  if (!canManage.value || failure.value) return;
  if (row && !availableActions(row.kind, row.state, true).includes(action))
    return;
  editing.value = { action, row };
  drawer.open();
}

/** 保存后由服务器重新读取列表。 */
function reload() {
  drawer.close();
  void gridApi.reload();
}

// 显示期间权限变动时关闭编辑器。
watch(canManage, (allowed) => {
  if (!allowed) drawer.close();
});
watch(canRead, (allowed) => {
  if (!allowed) revoke();
});
onBeforeUnmount(() => {
  pages.clear();
});
</script>

<template>
  <OsPage :description="$t('hcm.role.subtitle')" :title="$t('hcm.role.title')">
    <template v-if="canManage && !failure" #actions>
      <a-button type="primary" @click="openEditor('CREATE')">
        {{ $t('hcm.action.CREATE') }}
      </a-button>
    </template>

    <!-- 没读到可以重新读取，没有权限只说明原因。 -->
    <OsState
      v-if="failure === 'hcm.role.loadFailed'"
      kind="failed"
      :title="$t('hcm.role.heading')"
      @retry="reload"
    />
    <OsState
      v-else-if="failure || !canRead"
      kind="denied"
      :title="$t(failure || 'hcm.role.denied')"
    />
    <Grid v-show="canRead && !failure" :table-title="$t('hcm.role.heading')">
      <template #kind="{ row }">
        {{ $t(`hcm.kind.${row.kind}`) }}
      </template>
      <template #status="{ row }">
        <OsStatus :kind="row.state === 'ENABLED' ? 'good' : 'note'">
          {{ $t(`hcm.state.${row.state}`) }}
        </OsStatus>
      </template>
      <template #actions="{ row }">
        <RoleActions
          :can-manage="canManage"
          :row="row"
          @edit="openEditor($event, row)"
          @limit="openLimit(row)"
        />
      </template>
      <!-- 手机上一行写全：名称和状态、职责、编码，再是动作。 -->
      <template #card="{ row }">
        <div class="role-card">
          <p class="role-card-name">
            <strong>{{ row.name }}</strong>
            <OsStatus :kind="row.state === 'ENABLED' ? 'good' : 'note'">
              {{ $t(`hcm.state.${row.state}`) }}
            </OsStatus>
          </p>
          <p>{{ row.description || $t('os.none') }}</p>
          <p>
            {{ $t(`hcm.kind.${row.kind}`) }} · {{ row.code }} ·
            {{ $t('hcm.role.version') }} {{ row.version }}
          </p>
          <RoleActions
            :can-manage="canManage"
            :row="row"
            @edit="openEditor($event, row)"
            @limit="openLimit(row)"
          />
        </div>
      </template>
    </Grid>
    <Drawer
      :title="
        limitRole
          ? $t('hcm.scope.limit')
          : editing
            ? $t(`hcm.action.${editing.action}`)
            : ''
      "
      class="w-full sm:w-[480px]"
    >
      <ScopeEditor
        v-if="limitRole && canManage"
        :role="limitRole"
        @cancel="drawer.close()"
        @saved="reload"
      />
      <RoleEditor
        v-else-if="editing && canManage"
        :action="editing.action"
        :row="editing.row"
        @cancel="drawer.close()"
        @denied="revoke"
        @saved="reload"
      />
    </Drawer>
  </OsPage>
</template>

<style scoped>
.role-card {
  display: grid;
  gap: 2px;
  padding: var(--os-s2) 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
  white-space: normal;
}

.role-card p {
  margin: 0;
  overflow-wrap: anywhere;
}

.role-card p.role-card-name {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s1) var(--os-s3);
  align-items: center;
  font-size: var(--os-t-md);
  color: var(--os-ink);
}
</style>
