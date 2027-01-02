<script lang="ts" setup>
import type { FormInstance } from 'ant-design-vue';

import type { Resource, Row } from './model';
import type { OrgNode } from './tree-rows';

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

import { useVbenDrawer } from '@vben/common-ui';
import { useI18n } from '@vben/locales';

import { Button, Form, Pagination } from 'ant-design-vue';

import { saveDirectory } from '#/api/composables/directory';
import { OsNotice, OsPage, OsState, showToast } from '#/components/os';
import { useAuthStore } from '#/stores/authentication.store';

import AccessDrawer from '../access/access-drawer.vue';
import HoldsEntry from '../access/holds-entry.vue';
import ApprovalDrawer from '../opm/org_unit/approval-drawer.vue';
import { organizationChange, rootLocked } from '../opm/org_unit/book-root';
import { orgTree } from '../opm/org_unit/options';
import OrgPanel from '../opm/org_unit/org-panel.vue';
import UserBusiness from '../opm/user/list/user-business.vue';
import { canEditTree, treeChange } from '../permission/role/definitions';
import RoleMembers from '../permission/role/role-members.vue';
import RoleWorkspace from '../permission/role/role-workspace.vue';
import LinkSubmit from '../person-link/link-submit.vue';
import LinksEntry from '../person-link/links-entry.vue';
import { saveFailure } from './business';
import { canEditUserRole } from './capabilities';
import { directoryEmptyMessage, status, useDirectory } from './data';
import DirectoryFilters from './directory-filters.vue';
import DirectoryGrid from './directory-grid.vue';
import { headline } from './directory-head';
import DraftPreview from './draft-preview.vue';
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
import OrgPicker from './org-picker.vue';
import { useWords } from './words';

const props = defineProps<{ fields: Component; resource: Resource }>();
const { t } = useI18n({ messages, useScope: 'local' });
const w = useWords();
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
  scoped,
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
  showToast(t('orgApplied'));
  void observe();
}
watch([canReview, history], closeReview);
// 成员抽屉独立保存用户。不让角色字段修改或取消影响成员变更。
const selectedRole = shallowRef<Row>();
// 企业角色详情与通用权限树、成员编辑各用一个独立快照。
const selectedDefinition = shallowRef<Row>();
// 触发按钮不在了，焦点回到页面标题。
const sheet = ref<InstanceType<typeof OsPage>>();
function heading() {
  const title = (sheet.value?.$el as HTMLElement | undefined)?.querySelector?.(
    'h1',
  );
  title?.setAttribute('tabindex', '-1');
  return title;
}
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
  if (open) void nextTick(() => restoreFocus(definitionTrigger, heading()));
}
watch([canManage, definitions, failure], closeDefinition);
// 角色范围在角色目录申请，个人授权在用户目录申请，两处都能进入待核授权。能不能看由服务端逐次核权。
const reviewable = computed(
  () => (definitions.value || canInspectAccess.value) && !failure.value,
);
const creatable = computed(() =>
  bookRole.value ? canManage.value : writable.value,
);
// 申请在抽屉里存下，抽屉关闭后重新计数。
const holds = ref<InstanceType<typeof HoldsEntry>>();
watch([inspected, selectedDefinition], (next, prior) => {
  if (next.some((row, n) => !row && prior[n])) void holds.value?.count();
});
// 对应员工从用户详情提交，由另一位系统管理员在待核对应里核对。失去权限时提交页一起关掉。
const linkable = computed(() => enterpriseUser.value && !failure.value);
const links = ref<InstanceType<typeof LinksEntry>>();
const linking = shallowRef<{ reason: string; userId: number }>();
watch(linkable, (ok) => {
  if (!ok) linking.value = undefined;
});
const canViewMembers = computed(
  () => kind === 'role' && members.value.readable && !failure.value,
);
watch(canViewMembers, (ok) => {
  if (!ok) selectedRole.value = undefined;
});
onDeactivated(() => {
  inspected.value = undefined;
  linking.value = undefined;
  selectedRole.value = undefined;
  closeReview();
  closeDefinition();
});
// 稳定键直接取服务端编号，选择控件继续用同一份树。
function asTree(nodes: ReturnType<typeof orgTree>): OrgNode[] {
  return nodes.map((node) => ({
    key: node.value,
    title: node.title,
    children: asTree(node.children),
  }));
}
const branches = computed(() => asTree(orgTree(options.value.org)));
const hasTree = ['position', 'user'].includes(kind) && has('org');
const branchName = computed(
  () => options.value.org.find((row) => row.id === branch.value)?.name,
);
// 标题按已经查出的结果写，输入框里还没查的字不算。
const searched = ref('');
watch(rows, () => (searched.value = keyword.value.trim()));
// 标题写现在有几个，没读到时只写页面名。
const title = computed(() =>
  headline(
    {
      failure: failure.value,
      filtered: !!searched.value,
      kind,
      loading: loading.value,
      page: t(kind),
      size: total.value.size,
      total: total.value.text,
    },
    w,
  ),
);
function clearKeyword() {
  keyword.value = '';
  void load();
}
const form = ref<FormInstance>();
const draft = ref<Row>({});
const original = shallowRef<Row>({});
const baseline = shallowRef<Row>({});
const drawerBody = ref<HTMLElement>();
const confirming = ref(false);
let allowClose = false;
// 先关用户详情再打开提交页。中途选择继续编辑时作废。
let pendingLink: typeof linking.value;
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
      scoped: scoped.value,
      self: !!draft.value.id && draft.value.id === members.value.actor,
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
  pendingLink = undefined;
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
    linking.value = linkable.value ? pendingLink : undefined;
    pendingLink = undefined;
    if (!linking.value)
      void nextTick(() => restoreFocus(triggerFocus, heading()));
  },
});
// 关掉提交页。刚提交过的要算进入口数量，要看清单时直接打开。
function closeLink(view = false) {
  linking.value = undefined;
  if (view) return links.value?.open();
  void links.value?.count();
  void nextTick(() => restoreFocus(triggerFocus, heading()));
}
// 从用户详情去提交。有没保存的修改时，先按原来的规则问一次。
function requestLink(reason: string) {
  const userId = original.value.id;
  if (!userId || saving.value) return;
  pendingLink = { reason, userId };
  drawer.close();
}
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
  const base = { ...initial(kind, !!row), ...(row ? toRaw(row) : {}) };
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
  error.value = saveFailure(kind, reason, t);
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
  if (!payload) return showToast(t('same'));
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
  showToast(t('done'));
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
  <div>
    <OsPage ref="sheet" data-testid="directory-page" :title="title">
      <template #description>
        <span data-testid="page-name">{{ t(kind) }}</span>
        <span v-if="history && !failure">
          · {{ w('panel.day', { day: history.day ?? '' }) }}
        </span>
        <!-- 还没读到时不写数量，免得看成 0。 -->
        <span v-else-if="kind === 'org' && !failure && !loading">
          · {{ t('roots') }} {{ roots }}
        </span>
        <!-- 从组织页过来的，留一条回去的路。 -->
        <RouterLink
          v-if="originId && kind !== 'org' && !failure && !loading && related"
          class="directory-return os-link"
          data-testid="org-return"
          :to="{
            path: '/app/opm/org_unit',
            query: { fromOrg: String(originId) },
            state: { orgSearch: previousSearch },
          }"
        >
          ← {{ t('org') }} · {{ related.name }}
        </RouterLink>
      </template>
      <template v-if="reviewable || linkable || creatable" #actions>
        <HoldsEntry
          v-if="reviewable"
          ref="holds"
          :actor="members.actor"
          @saved="load(page)"
        />
        <LinksEntry v-if="linkable" ref="links" @saved="load(page)" />
        <Button
          v-if="creatable"
          data-testid="create"
          type="primary"
          @click="edit()"
        >
          {{ t(`${kind}Add`) }}
        </Button>
      </template>
      <template #top>
        <DirectoryFilters
          v-model:keyword="keyword"
          v-model:role-kind="roleKind"
          v-model:role-state="roleState"
          :definitions="definitions && !failure"
          :denied="failure === 'denied'"
          :history="history?.historyAllowed ? history : undefined"
          :loading="loading"
          :resource="kind"
          @observe="observe"
          @refresh="load(page)"
          @search="load()"
        />
      </template>
      <OsNotice
        v-if="failure"
        :data-testid="failure === 'denied' ? 'no-access' : 'load-error'"
        :kind="failure === 'denied' ? 'note' : 'bad'"
      >
        {{ t(failureMessage) }}
        <template #action>
          <div class="directory-retry">
            <Button
              v-if="businessDay"
              data-testid="org-today"
              @click="observe()"
            >
              {{ t('orgToday') }}
            </Button>
            <Button data-testid="retry" @click="load(page)">
              {{ t('retry') }}
            </Button>
          </div>
        </template>
      </OsNotice>
      <div
        v-show="!failure"
        class="directory-body"
        :class="{ 'directory-split': hasTree }"
      >
        <aside v-if="hasTree" :aria-label="t('branches')">
          <OrgPicker
            :all="t('all')"
            :current="branchName"
            :label="t('branches')"
            :nodes="branches"
            prefix="branch"
            :selected="branch"
            @select="select"
          />
        </aside>
        <div class="directory-main">
          <!-- 第一次读取画轮廓，超过 5 秒说明比平时慢。 -->
          <OsState
            v-if="loading && rows.length === 0"
            data-testid="reading"
            kind="loading"
          />
          <OsState
            v-else-if="rows.length === 0"
            data-testid="empty"
            kind="empty"
            :title="
              t(directoryEmptyMessage(!!keyword.trim(), !!history?.limited))
            "
          >
            <Button
              v-if="keyword.trim()"
              class="mt-3"
              data-testid="clear-filter"
              @click="clearKeyword"
            >
              {{ t('clearFilter') }}
            </Button>
          </OsState>
          <!-- 受限空树只保留已有联系说明，零行时不显示组织详情。 -->
          <div
            v-show="
              rows.length > 0 || (!loading && !failure && history?.limited)
            "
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
              @clear="clearKeyword"
              @reload="load()"
            />
            <div v-else class="directory-sheet">
              <DirectoryGrid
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
          </div>
          <Pagination
            v-if="kind !== 'org' && total.size > 0"
            class="directory-pages"
            :current="page"
            :page-size="size"
            :total="total.size"
            show-size-changer
            @change="load"
          />
        </div>
      </div>
    </OsPage>
    <AccessDrawer
      v-if="canInspectAccess && inspected"
      :row="inspected"
      :actor="members.actor"
      @close="inspected = undefined"
    />
    <LinkSubmit
      v-if="linkable && linking"
      :reason="linking.reason"
      :user-id="linking.userId"
      @close="closeLink()"
      @view="closeLink(true)"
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
      class="w-[480px] max-w-full"
      :title="t(kind + (original.id ? 'Edit' : 'Add'))"
    >
      <div
        ref="drawerBody"
        class="directory-drawer"
        data-testid="directory-body"
      >
        <div class="directory-form" data-testid="directory-form-scroll">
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
            @link="requestLink"
            @saved="saved"
            @cancel="drawer.close()"
          />
          <!-- 保存以前先看清改了哪几项，停用另外说明影响。 -->
          <DraftPreview
            v-if="!userForm?.impact"
            :kind="kind"
            :old="original"
            :options="options"
            :row="draft"
          />
          <OsNotice v-if="error" data-testid="save-error" kind="bad">
            {{ error }}
          </OsNotice>
        </div>
        <footer
          v-if="!userForm?.impact"
          class="directory-actions"
          data-testid="directory-actions"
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
  </div>
</template>
<style scoped>
/* 跟在说明文字后面，留一点空。 */
.directory-return {
  margin-left: var(--os-s2);
}

.directory-retry {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
}

/* 左边选组织，右边清单。屏幕窄了组织收成一个按钮，排到上面。 */
.directory-split {
  display: grid;
  grid-template-columns: 220px minmax(0, 1fr);
  gap: var(--os-s4);
  align-items: start;

  @media (width <= 1180px) {
    grid-template-columns: minmax(0, 1fr);
    gap: var(--os-s4);
  }
}

/* 清单要能缩，不把页面撑宽。 */
.directory-main {
  min-width: 0;
}

.directory-sheet {
  min-width: 0;
  overflow: hidden;
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);

  @media (width <= 760px) {
    padding: var(--os-s1) var(--os-s4);
  }
}

/* 分页靠右，手机上靠左。 */
.directory-pages {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  margin-top: var(--os-s4);

  @media (width <= 760px) {
    justify-content: flex-start;
  }
}

/* 侧栏里只有表单滚动，底部按钮一直看得见。 */
.directory-drawer {
  position: relative;
  display: flex;
  flex-direction: column;
  height: 100%;
}

/* 表单滚到底也不带动后面的页面。 */
.directory-form {
  flex: 1;
  min-height: 0;
  padding: var(--os-s1);
  overflow-y: auto;
  overscroll-behavior: contain;

  /* 手机用数字键盘填，加减的小箭头手指点不准，不显示。 */
  :deep(.ant-input-number-handler-wrap) {
    @media (width <= 760px) {
      display: none;
    }
  }
}

.directory-actions {
  display: flex;
  gap: var(--os-s2);
  justify-content: flex-end;
  padding: var(--os-s3) 0 0;
  border-top: var(--os-bw) solid var(--os-line);
}
</style>
