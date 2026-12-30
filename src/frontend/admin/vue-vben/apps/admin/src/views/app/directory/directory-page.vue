<script lang="ts" setup>
import type { FormInstance } from 'ant-design-vue';

import type { Resource, Row } from './model';

import { useRoute } from 'vue-router';

// Holo 通用目录列表，共用分页、回读和 Vben 抽屉。各资源仍各自维护表单。
import type { Component } from 'vue';
import {
  computed,
  nextTick,
  onActivated,
  onDeactivated,
  onMounted,
  ref,
  shallowRef,
  toRaw,
  watch,
} from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';
import { useI18n } from '@vben/locales';

import {
  Alert,
  Button,
  Empty,
  Form,
  Input,
  message,
  Pagination,
  Select,
  Spin,
  Tree,
} from 'ant-design-vue';

import { saveDirectory } from '#/api/composables/directory';
import { useAuthStore } from '#/stores/authentication.store';

import AccessDrawer from '../access/access-drawer.vue';
import ApprovalDrawer from '../opm/org_unit/approval-drawer.vue';
import { organizationChange, rootLocked } from '../opm/org_unit/book-root';
import HistoryToolbar from '../opm/org_unit/history-toolbar.vue';
import { orgTree } from '../opm/org_unit/options';
import OrgPanel from '../opm/org_unit/org-panel.vue';
import UserBusiness from '../opm/user/list/user-business.vue';
import { canEditTree, treeChange } from '../permission/role/definitions';
import RoleMembers from '../permission/role/role-members.vue';
import RoleWorkspace from '../permission/role/role-workspace.vue';
import { directoryConflict } from './business';
import { canEditUserRole } from './capabilities';
import { directoryEmptyMessage, status, useDirectory } from './data';
import DirectoryGrid from './directory-grid.vue';
import DrawerDiscard from './drawer-discard.vue';
import {
  closeDecision,
  draftChanged,
  focusFirst,
  restoreFocus,
  useDrawerKeys,
} from './drawer-layer';
import { messages } from './locales';
import { bookUserChange, change, initial } from './model';

const props = defineProps<{ fields: Component; resource: Resource }>();
const { t } = useI18n({ messages, useScope: 'local' });
const kind = props.resource;
const auth = useAuthStore();
const editingAccount = ref(false);
const userForm = ref<InstanceType<typeof UserBusiness>>();
const {
  branch,
  bookRole,
  business,
  businessDay,
  canManage,
  canInspectAccess,
  canReview,
  clear,
  definitions,
  enterpriseUser,
  failure,
  has,
  history,
  keyword,
  load,
  loading,
  members,
  observe,
  options,
  orgAccess,
  page,
  roleKind,
  roleState,
  roots,
  rows,
  select,
  size,
  total,
  workspace,
  writable,
} = useDirectory(kind);
const failureMessage = computed(() =>
  kind === 'role' && failure.value === 'denied' ? 'deniedRole' : failure.value,
);
// 独立权限详情不接受资料草稿，切换候选、离开或收权即清空。
const inspected = shallowRef<Row>();
watch([canInspectAccess, rows], ([allowed, current]) => {
  const prior = inspected.value;
  if (!prior) return;
  // 搜索的异步结果可能晚于点击到达，同一有效版本可以继续核查。
  const next = current.find((v) => v.id === prior.id);
  if (
    !allowed ||
    !next ||
    next.status !== prior.status ||
    next.version !== prior.version
  ) {
    inspected.value = undefined;
  }
});
// 只从原组织表格发起核准办理，查询、离开或切账即释放旧审批内容。
const reviewing = shallowRef<Row>();
function closeReview() {
  reviewing.value = undefined;
}
function reviewNode(row: Row) {
  if (canReview.value && row.status === 'ON' && row.history)
    reviewing.value = row;
}
// 成功后回到企业当天，预约事项未到生效日时当前树仍显示原关系。
function applied() {
  closeReview();
  message.success(t('orgApplied'));
  void observe();
}
watch([canReview, history], closeReview);
// 成员抽屉独立保存用户。不让角色字段修改或取消影响成员变更。
const selectedRole = shallowRef<Row>();
// 企业角色详情与通用权限树、成员编辑各用一个独立快照。
const selectedDefinition = shallowRef<Row>();
const heading = ref<HTMLElement>();
let definitionTrigger: HTMLElement | null = null;
function showDefinition(row: Row = {}) {
  definitionTrigger = document.activeElement as HTMLElement | null;
  if (
    definitions.value &&
    !failure.value &&
    (row.definition || canManage.value)
  )
    selectedDefinition.value = row;
}
function closeDefinition() {
  const open = !!selectedDefinition.value;
  selectedDefinition.value = undefined;
  if (open) void nextTick(() => restoreFocus(definitionTrigger, heading.value));
}
watch([canManage, definitions, failure], closeDefinition);
const canViewMembers = computed(
  () => kind === 'role' && members.value.readable && !failure.value,
);
watch(canViewMembers, (ok) => {
  if (!ok) selectedRole.value = undefined;
});
onDeactivated(() => {
  inspected.value = undefined;
  selectedRole.value = undefined;
  closeReview();
  closeDefinition();
});
// Ant Tree 的稳定键直接取服务端编号，选择控件继续用同一份树。
interface Branch {
  key: number; // 树节点主键
  title: string; // 可辨识名称
  children: Branch[]; // 可见下级
}
function asTree(nodes: ReturnType<typeof orgTree>): Branch[] {
  return nodes.map((node) => ({
    key: node.value,
    title: node.title,
    children: asTree(node.children),
  }));
}
const branches = computed(() => asTree(orgTree(options.value.org)));
const hasTree = ['position', 'user'].includes(kind) && has('org');
const form = ref<FormInstance>();
const draft = ref<Row>({});
const original = shallowRef<Row>({});
const baseline = shallowRef<Row>({});
const drawerBody = ref<HTMLElement>();
const confirming = ref(false);
let allowClose = false;
let priorFocus: HTMLElement | null = null;
let triggerFocus: HTMLElement | null = null;
// 非本次授权的角色与工作台账号状态只读，不移除原有值。
const extraFields = computed(() => {
  if (bookRole.value) return { permissionsOnly: true };
  if (kind === 'user') {
    return {
      books: orgAccess.value.books,
      freshIdentity: userForm.value?.fresh,
      managedRoles: userForm.value?.managedRoles,
      roleReadonly: !canEditUserRole(members.value, draft.value),
      statusHint: workspace.value
        ? t(enterpriseUser.value ? 'userStatusHint' : 'accountHint')
        : undefined,
    };
  }
  // 核准根禁止改隶，新增及其他组织均必须选择上级。
  if (kind === 'org' && orgAccess.value.books) {
    const locked = rootLocked(orgAccess.value, original.value);
    return { locked, parentRequired: !locked };
  }
  return {};
});
const saving = ref(false);
const error = ref('');
let key = '';
let opened = false;
let submitted = '';

// 草稿和幂等键随抽屉生命周期清理。
function reset() {
  editingAccount.value = false;
  original.value = {};
  baseline.value = {};
  draft.value = {};
  confirming.value = false;
  error.value = '';
  key = '';
  submitted = '';
}

// 目录抽屉只拦截有稿关闭；保存成功或撤权清场使用受控直关。
function beforeClose() {
  if (allowClose) return true;
  const decision = closeDecision({
    busy: saving.value || !!userForm.value?.busy,
    candidate: false,
    confirming: confirming.value,
    dirty: !!userForm.value?.dirty || draftChanged(baseline.value, draft.value),
  });
  if (decision === 'confirm') {
    priorFocus = document.activeElement as HTMLElement | null;
    confirming.value = true;
  }
  return decision === 'close';
}
function continueEdit() {
  confirming.value = false;
  void nextTick(() => priorFocus?.focus());
}
const [Drawer, drawer] = useVbenDrawer({
  closeOnClickModal: false,
  closeOnPressEscape: false,
  openAutoFocus: false,
  footer: false,
  onBeforeClose: beforeClose,
  onOpenChange(open) {
    if (open) {
      void nextTick(() => drawerBody.value && focusFirst(drawerBody.value));
      return;
    }
    reset();
    void nextTick(() => restoreFocus(triggerFocus, heading.value));
  },
});
// 活动层以真实容器为界，确认层有自己的按键处理。
useDrawerKeys(drawerBody, confirming, () => drawer.close());
// 明确放弃时绕开重复确认。
function discard() {
  allowClose = true;
  confirming.value = false;
  drawer.close();
}

// 编辑前补齐省略的零值。两个独立副本保证取消和掩码比较不受双向绑定影响。
function edit(row?: Row) {
  if (!writable.value || saving.value) return;
  allowClose = false;
  triggerFocus = document.activeElement as HTMLElement | null;
  if (definitions.value && !row) return showDefinition();
  if (bookRole.value && !canEditTree(row)) return;
  reset();
  const base = { ...initial(kind), ...(row ? toRaw(row) : {}) };
  // 新建组织默认放在已核准的企业根下，允许另选有效上级。
  if (!row && kind === 'org' && orgAccess.value.rootId)
    base.parentId = orgAccess.value.rootId;
  if (!row && kind === 'position' && branch.value)
    base.orgUnitId = branch.value;
  original.value = row ? structuredClone(base) : {};
  baseline.value = structuredClone(base);
  draft.value = structuredClone(base);
  editingAccount.value = enterpriseUser.value;
  drawer.open();
}

// 冲突留在抽屉，可取消并刷新。撤权立即丢弃旧数据。
function reject(reason: unknown) {
  if (status(reason) === 403) {
    clear('denied');
    return;
  }
  const detail = (reason as { message?: string })?.message;
  error.value =
    status(reason) === 409
      ? directoryConflict(kind, reason, t)
      : detail || t('error');
}

// 账套目录按资源收窄提交内容，其他模式沿用原字段掩码。
function payloadForDraft() {
  if (history.value) return;
  if (kind === 'org')
    return organizationChange(
      orgAccess.value,
      original.value,
      draft.value,
      key,
    );
  if (bookRole.value) return treeChange(original.value, draft.value, key);
  if (kind === 'user' && orgAccess.value.books)
    return bookUserChange(original.value, draft.value, key);
  return change(kind, original.value, draft.value, key);
}

// 同一草稿重试使用相同请求键。成功后刷新对象和候选。
async function submit() {
  const body = JSON.stringify(draft.value);
  if (body !== submitted) key = crypto.randomUUID();
  submitted = body;
  const payload = payloadForDraft();
  // 只有明确身份、范围或管理员操作才转到同页统一预览。
  if (userForm.value?.sensitive) {
    await userForm.value.prepare(payload);
    return;
  }
  if (!payload) return void message.info(t('same'));
  try {
    await saveDirectory(kind, payload);
  } catch (error_) {
    reject(error_);
    return;
  }
  saving.value = false;
  await saved();
}

// 本人身份或管理权限变化时退出旧会话，其余场景按当前权限回读列表。
async function saved(release = false) {
  allowClose = true;
  drawer.close();
  message.success(t('done'));
  if (release) return auth.logout(false);
  await load(page.value);
}

// 校验前即加锁，防止双击并发提交。
async function save() {
  if (
    saving.value ||
    !writable.value ||
    !form.value ||
    userForm.value?.busy ||
    userForm.value?.loading ||
    userForm.value?.impact
  )
    return;
  saving.value = true;
  error.value = '';
  try {
    await form.value.validate();
    if (writable.value) await submit();
  } catch {
    // Ant 表单会在对应字段显示校验失败原因。
  } finally {
    saving.value = false;
    if (!writable.value) drawer.close();
  }
}
watch(writable, (ok) => {
  if (!ok) {
    editingAccount.value = false;
    confirming.value = false;
    allowClose = true;
    drawer.close();
  }
});
onDeactivated(() => {
  if (editingAccount.value) {
    editingAccount.value = false;
    confirming.value = false;
    allowClose = true;
    drawer.close();
  }
});
// 路由只提供定位提示，列表、候选和数据范围必须重新读取。
const route = useRoute();
const originId = ref<number>();
const previousSearch = ref('');
const related = computed(() =>
  options.value.org.find((o) => o.id === originId.value),
);
function openDirectory() {
  const raw = route?.query?.fromOrg;
  const id =
    typeof raw === 'string' && /^[1-9]\d{0,9}$/u.test(raw)
      ? Number(raw)
      : undefined;
  const query = window.history.state?.orgSearch;
  previousSearch.value = typeof query === 'string' ? query.slice(0, 150) : '';
  const prior = originId.value;
  originId.value = id;
  if (raw !== undefined && (!id || !has('org'))) return clear('denied');
  if (id || prior) {
    keyword.value = kind === 'org' ? previousSearch.value : '';
    if (hasTree || kind === 'role') branch.value = id;
  }
  void load(id ? 1 : page.value);
}
watch(
  () => route?.query?.fromOrg,
  (next, previous) => {
    if (next === previous || !route?.path) return;
    const pages = {
      org: '/app/opm/org_unit',
      position: '/app/opm/position',
      user: '/app/opm/user/list',
      role: '/app/permission/role',
    };
    if (route.path === pages[kind]) openDirectory();
  },
);
onMounted(openDirectory);
onActivated(() => {
  if (opened) openDirectory();
  opened = true;
});
</script>
<template>
  <Page auto-content-height>
    <section
      data-testid="directory-page"
      class="bg-card flex h-full min-h-[420px] flex-col rounded-lg p-5"
    >
      <header class="mb-5 flex flex-wrap items-center gap-3">
        <h2 ref="heading" class="text-lg font-semibold" tabindex="-1">
          {{ t(kind) }}
        </h2>
        <RouterLink
          v-if="originId && kind !== 'org' && !failure && !loading && related"
          class="text-primary"
          data-testid="org-return"
          :to="{
            path: '/app/opm/org_unit',
            query: { fromOrg: String(originId) },
            state: { orgSearch: previousSearch },
          }"
        >
          ← {{ t('org') }} · {{ related.name }}
        </RouterLink>
        <template v-if="!failure">
          <span data-testid="total" class="text-muted-foreground text-sm">{{
            t('total', { n: total.text })
          }}</span>
          <span
            v-if="kind === 'org' && !history"
            class="text-muted-foreground text-sm"
          >
            {{ t('roots') }} {{ roots }}
          </span>
        </template>
        <div class="ml-auto flex flex-wrap gap-2">
          <HistoryToolbar
            v-if="history && history.historyAllowed"
            :tree="history"
            :loading="loading"
            @observe="observe"
          />
          <!-- 来源与业务状态来自同一个角色定义，和 Holo 的启停标志分别处理。 -->
          <template v-if="definitions && !failure">
            <Select
              v-model:value="roleKind"
              class="w-36"
              data-testid="role-kind"
              :options="
                ['', 'PRESET', 'CUSTOM'].map((value) => ({
                  value,
                  label: t(value || 'allKinds'),
                }))
              "
              @change="load()"
            />
            <Select
              v-model:value="roleState"
              class="w-32"
              data-testid="role-state"
              :options="
                ['', 'DRAFT', 'ENABLED', 'DISABLED', 'ARCHIVED'].map(
                  (value) => ({ value, label: t(value || 'allStates') }),
                )
              "
              @change="load()"
            />
          </template>
          <Input
            v-if="failure !== 'denied'"
            v-model:value="keyword"
            allow-clear
            data-testid="keyword"
            class="w-56"
            :placeholder="t(kind === 'user' ? 'person' : 'keyword')"
            @press-enter="load()"
          />
          <Button
            v-if="failure !== 'denied'"
            data-testid="search"
            @click="load()"
          >
            {{ t('search') }}
          </Button>
          <Button data-testid="refresh" @click="load(page)">
            {{ t('refresh') }}
          </Button>
          <Button
            v-if="bookRole ? canManage : writable"
            data-testid="create"
            type="primary"
            @click="edit()"
          >
            {{ t(`${kind}Add`) }}
          </Button>
        </div>
      </header>
      <Alert
        v-if="failure"
        show-icon
        :data-testid="failure === 'denied' ? 'no-access' : 'load-error'"
        :type="failure === 'denied' ? 'warning' : 'error'"
        :message="t(failureMessage)"
      >
        <template #action>
          <Button v-if="businessDay" data-testid="org-today" @click="observe()">
            {{ t('orgToday') }}
          </Button>
          <Button data-testid="retry" @click="load(page)">
            {{ t('retry') }}
          </Button>
        </template>
      </Alert>
      <div v-show="!failure" class="flex min-h-0 flex-1 gap-4">
        <aside v-if="hasTree" class="w-60 shrink-0 overflow-auto border-r pr-3">
          <h3 class="mb-3 font-medium">{{ t('branches') }}</h3>
          <Button
            block
            :type="branch ? 'text' : 'primary'"
            :ghost="!branch"
            :class="{ '!text-current': branch }"
            @click="select()"
          >
            {{ t('all') }}
          </Button>
          <Tree
            v-if="branches.length > 0"
            class="mt-3"
            :tree-data="branches"
            :selected-keys="branch ? [branch] : []"
            block-node
            default-expand-all
            @select="(_, event) => select(Number(event.node.key))"
          >
            <template #title="item">
              <span :data-testid="`branch-${item.key}`">{{ item.title }}</span>
            </template>
          </Tree>
        </aside>
        <main class="relative flex min-w-0 flex-1 flex-col">
          <Spin v-if="loading" class="absolute right-2 top-2 z-10" />
          <Empty
            v-if="!loading && rows.length === 0"
            class="my-auto"
            data-testid="empty"
            :description="
              t(directoryEmptyMessage(!!keyword.trim(), !!history?.limited))
            "
          >
            <Button
              v-if="keyword.trim()"
              data-testid="clear-filter"
              @click="
                keyword = '';
                load();
              "
            >
              {{ t('clearFilter') }}
            </Button>
          </Empty>
          <!-- 受限空树只保留已有联系说明，零行时不显示组织详情。 -->
          <div
            v-show="
              rows.length > 0 || (!loading && !failure && history?.limited)
            "
            class="min-h-0 flex-1"
          >
            <OrgPanel
              :tree="history"
              v-if="history"
              :origin-id="originId"
              :search="keyword"
              :position-access="has('position')"
              :account-access="has('user')"
              :role-access="has('role')"
              :all="options.org"
              :rows="rows"
              :review="canReview"
              :limited="!!history.limited"
              :leaders="!!history.leadersVisible"
              :date="history.day"
              :filtered="!!keyword"
              @review="reviewNode"
              @clear="
                keyword = '';
                load();
              "
              @reload="load()"
            />
            <DirectoryGrid
              v-else
              :key="String(definitions)"
              :business-tree="!!history"
              :inspect-user="canInspectAccess"
              @inspect="inspected = $event"
              :definitions="definitions"
              :book-role="bookRole"
              @definition="showDefinition"
              :business="business && !enterpriseUser"
              :members="canViewMembers"
              :resource="kind"
              :rows="rows"
              :options="options"
              :writable="history ? canReview : writable"
              :has="has"
              @edit="edit"
              @review="reviewNode"
              @members="selectedRole = $event"
              @saved="load(page)"
            />
          </div>
          <Pagination
            v-if="kind !== 'org' && total.size > 0"
            class="mt-4 self-end"
            :current="page"
            :page-size="size"
            :total="total.size"
            show-size-changer
            @change="load"
          />
        </main>
      </div>
    </section>
    <AccessDrawer
      v-if="canInspectAccess && inspected"
      :row="inspected"
      :actor="members.actor"
      @close="inspected = undefined"
    />
    <ApprovalDrawer
      v-if="history && canReview && reviewing"
      :tree="history"
      :row="reviewing"
      @close="closeReview"
      @denied="clear('denied')"
      @saved="applied"
    />
    <RoleWorkspace
      v-if="definitions && selectedDefinition"
      :row="selectedDefinition.definition"
      :directory="selectedDefinition"
      :permissions="has('role', 'write') ? options.permission : undefined"
      :show-members="canViewMembers && !!selectedDefinition.version"
      @members="
        selectedRole = selectedDefinition;
        closeDefinition();
      "
      :writable="canManage"
      @close="closeDefinition"
      @denied="clear('denied')"
      @saved="load(page)"
    />
    <!-- 仅当两份目录都可见时才挂载，离开页面会释放候选。 -->
    <RoleMembers
      v-if="canViewMembers && selectedRole"
      :role="selectedRole"
      :origin="related"
      :access="
        definitions && selectedRole.definition?.state !== 'ENABLED'
          ? { ...members, writable: false }
          : members
      "
      @saved="load(page)"
      @denied="clear('denied')"
      @close="selectedRole = undefined"
    />
    <Drawer
      class="w-[560px] max-w-full"
      :title="t(kind + (original.id ? 'Edit' : 'Add'))"
    >
      <div ref="drawerBody" class="relative" data-testid="directory-body">
        <div
          data-testid="directory-form-scroll"
          class="max-h-[calc(100dvh-12rem)] min-h-0 scroll-pb-6 overflow-y-auto overscroll-contain pr-2"
        >
          <Form ref="form" layout="vertical" :model="draft" :disabled="saving">
            <component
              v-if="!userForm?.impact"
              :is="fields"
              v-model="draft"
              :options="options"
              v-bind="extraFields"
            />
          </Form>
          <UserBusiness
            v-if="editingAccount && enterpriseUser"
            ref="userForm"
            :row="original"
            :orgs="options.org"
            :positions="options.position"
            :roles="options.role"
            :can-assign="members.writable"
            @denied="clear('denied')"
            @saved="saved"
            @cancel="drawer.close()"
          />
          <Alert
            v-if="error"
            class="mb-3 scroll-mb-24"
            type="error"
            :message="error"
            show-icon
          />
        </div>
        <footer
          v-if="!userForm?.impact"
          data-testid="directory-actions"
          class="bg-card sticky bottom-0 z-10 flex shrink-0 justify-end gap-2 border-t py-3"
        >
          <Button
            data-testid="cancel"
            :disabled="saving"
            @click="drawer.close()"
          >
            {{ t('cancel') }}
          </Button>
          <Button
            data-testid="save"
            :disabled="userForm?.loading || userForm?.busy"
            type="primary"
            :loading="saving"
            @click="save"
          >
            {{ t(userForm?.sensitive ? 'previewUser' : 'save') }}
          </Button>
        </footer>
        <DrawerDiscard
          :open="confirming"
          @continue="continueEdit"
          @discard="discard"
        />
      </div>
    </Drawer>
  </Page>
</template>
