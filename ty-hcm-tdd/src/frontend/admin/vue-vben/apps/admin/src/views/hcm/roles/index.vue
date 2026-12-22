<script lang="ts" setup>
// 企业角色目录，仅展示授权响应。列表分页由服务端执行。
import type { VbenFormProps } from '@vben/common-ui';

import type { RoleAction } from './role-form';

import type { VxeGridProps } from '#/adapter/vxe-table';
import type { HcmRole } from '#/api';

import { computed, onBeforeUnmount, ref, watch } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';
import { useAccessStore, useUserStore } from '@vben/stores';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { PaginationQuery, useHcmRoles } from '#/api';

import ScopeEditor from '../allocations/scope-editor.vue';
import { eligible } from '../allocations/scope-form';
import { currentDenial, remainingAccess } from './role-access';
import RoleEditor from './role-editor.vue';
import { availableActions } from './role-form';
import { latestPage } from './role-session';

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

const gridOptions: VxeGridProps<HcmRole> = {
  height: 'auto',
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
  columns: [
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
      width: 294,
      slots: { default: 'actions' },
    },
  ],
};

const [Grid, gridApi] = useVbenVxeGrid({ formOptions, gridOptions });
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
  <Page auto-content-height>
    <div
      v-if="failure || !canRead"
      class="bg-card mb-3 rounded-lg p-5"
      role="alert"
    >
      {{ $t(failure || 'hcm.role.denied') }}
      <a-button
        v-if="failure === 'hcm.role.loadFailed'"
        type="link"
        @click="reload"
      >
        {{ $t('hcm.role.refresh') }}
      </a-button>
    </div>
    <Grid v-show="canRead && !failure" :table-title="$t('hcm.role.heading')">
      <template #toolbar-tools>
        <a-button v-if="canManage" type="primary" @click="openEditor('CREATE')">
          {{ $t('hcm.action.CREATE') }}
        </a-button>
      </template>
      <template #kind="{ row }">
        {{ $t(`hcm.kind.${row.kind}`) }}
      </template>
      <template #status="{ row }">
        <a-tag
          :color="
            row.state === 'ENABLED'
              ? 'green'
              : row.state === 'DRAFT'
                ? 'blue'
                : 'default'
          "
        >
          {{ $t(`hcm.state.${row.state}`) }}
        </a-tag>
      </template>
      <template #actions="{ row }">
        <a-button
          v-if="canManage && eligible(row)"
          type="link"
          size="small"
          :data-limit="row.name"
          @click="openLimit(row)"
        >
          {{ $t('hcm.scope.limit') }}
        </a-button>
        <span
          v-if="row.kind === 'PRESET'"
          class="text-muted-foreground text-xs"
        >
          {{ $t('hcm.role.protected') }}
        </span>
        <span
          v-else-if="
            availableActions(row.kind, row.state, canManage).length === 0
          "
          class="text-muted-foreground text-xs"
        >
          {{ $t('hcm.role.readonly') }}
        </span>
        <a-button
          v-for="action in availableActions(row.kind, row.state, canManage)"
          :key="action"
          :danger="action === 'ARCHIVE' || action === 'DISABLE'"
          size="small"
          type="link"
          @click="openEditor(action, row)"
        >
          {{ $t(`hcm.action.${action}`) }}
        </a-button>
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
      class="w-full sm:w-[500px]"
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
  </Page>
</template>
