<script lang="ts" setup>
// 角色成员与用户页共用通用关系更新和受控业务办理。
import type { MemberAccess } from '../../directory/capabilities';
import type { Row } from '../../directory/model';

import {
  computed,
  defineAsyncComponent,
  onBeforeUnmount,
  onMounted,
  reactive,
  ref,
  shallowRef,
  watch,
} from 'vue';

import { useI18n } from '@vben/locales';
import { useAccessStore } from '@vben/stores';

// 复用平台的抽屉、分页与提示组件。
import {
  Alert,
  Button,
  Checkbox,
  Drawer,
  Empty,
  Input,
  message,
  Pagination,
  Spin,
} from 'ant-design-vue';

import { enterpriseUsers } from '#/api/composables/enterprise-users';
import { useAuthStore } from '#/stores/authentication.store';

import { vGrantLayer } from '../../access/reason';
import { editorAllowed, matchesEditor } from '../../opm/user/list/editor';
import UserBusiness from '../../opm/user/list/user-business.vue';
import { memberMessages } from './member-messages';
import { MemberSession } from './member-session';

// 仅从角色行和已登录人的当前授权构造编辑上下文。
const props = defineProps<{
  access: MemberAccess; // 查看与维护权限
  origin?: Row; // 当日获权的组织来源
  role: Row; // 原角色编号
}>();
const emit = defineEmits<{
  close: []; // 释放本次编辑
  denied: []; // 权限失效
  saved: []; // 回读外层角色页
}>();
const { t } = useI18n({ messages: memberMessages, useScope: 'local' });
const permissions = useAccessStore();
const auth = useAuthStore();
const session = reactive(new MemberSession(() => props.access));
const account = shallowRef<Row>();
const business = ref<InstanceType<typeof UserBusiness>>();
// 实际权限仍从原个人授权页和模拟服务核查，不能按角色目录推断。
const AccessDrawer = defineAsyncComponent(
  () => import('../../access/access-drawer.vue'),
);
const inspecting = ref(false);
const directoryOnly = ref(false);
watch(account, () => {
  inspecting.value = false;
});
const keyword = ref('');
const page = ref(1);
const size = 10;

// 同名人员按用户名识别；既有成员排在首屏，勾选中不改变顺序。
const matching = computed(() => {
  const search = keyword.value.trim().toLowerCase();
  const selected = new Set(session.role?.memberIds);
  return session.users
    .filter((row) => label(row).toLowerCase().includes(search))
    .sort(
      (a, b) =>
        Number(selected.has(b.id ?? 0)) - Number(selected.has(a.id ?? 0)),
    );
});
const visible = computed(() =>
  matching.value.slice((page.value - 1) * size, page.value * size),
);
// 当前角色不可维护时只展示用户。
const writable = computed(
  () =>
    props.access.writable &&
    !session.role?.protected &&
    session.role?.code !== 'platform:admin' &&
    session.role?.status === 'ON',
);

// 受保护的管理员仅在业务入口办理，所有动作仍由用户编辑服务逐项核准。
const canManage = computed(
  () =>
    props.access.writable &&
    editorAllowed(permissions.accessCodes) &&
    session.role?.status === 'ON' &&
    session.role.id === props.role.id &&
    session.role.code === props.role.code,
);

// 管理员只能办理受控动作，普通分配单独说明勾选与业务范围的区别。
const hint = computed(() => {
  if (!canManage.value) return writable.value ? 'hint' : 'view';
  if (session.role?.code === 'platform:admin') return 'adminHint';
  return directoryOnly.value ? 'linkOnly' : 'businessFirst';
});

// 仅选择刚刚回读的其他有效账号，禁止将未提交的目录勾选带入业务办理。
function eligible(row: Row) {
  return (
    canManage.value &&
    row.id &&
    row.id !== props.access.actor &&
    row.status === 'NORMAL' &&
    /^\d+$/.test(row.version ?? '') &&
    !session.busy &&
    !session.issue &&
    !session.pending
  );
}

// 原管理员立即交接时释放登录态，其他变更回读双方最新关系。
async function completed(release: boolean) {
  account.value = undefined;
  if (release) {
    emit('close');
    return auth.logout(false);
  }
  await refresh();
  if (session.role) message.success(t('saved'));
}

// 选中某一账号后其余行不可修改，防止多人操作部分成功。
function unavailable(row: Row) {
  return (
    session.busy ||
    session.projected?.id === row.id ||
    Boolean(session.issue) ||
    !session.editable(row) ||
    Boolean(session.pending && session.pending.current.id !== row.id)
  );
}

// 现有和预约的业务分配只能通过同一用户办理流程调整。
function toggle(row: Row) {
  if (unavailable(row)) return;
  if (!canManage.value || session.pending) return session.toggle(row);
  return session.check(row, async (userId) => {
    const view = await enterpriseUsers.ReadEditor({ userId });
    if (!canManage.value || !matchesEditor(view, row)) return;
    return Boolean(
      view.assignments?.some((a) => a.roleId === session.role?.id),
    );
  });
}

// 登录名辅助识别，避免姓名重复。
function label(row: Row) {
  return [row.realname, row.username].filter(Boolean).join(' · ');
}

// 明确标识不可变更的账号。
function note(row: Row) {
  if (row.protected) return t('protected');
  if (row.id === props.access.actor) return t('self');
  return row.status === 'NORMAL' ? '' : t('disabled');
}

// 重新获取两侧数据，不延用旧请求或版本。
async function refresh() {
  page.value = 1;
  await session.open(props.role);
  if (session.role) emit('saved');
}

// 经用户确认后才发一次用户变更；只有双向回读一致才提示成功。
async function save() {
  const saved = await session.save(
    permissions.accessCodes.includes('hcm:books:enabled'),
  );
  if (saved) {
    message.success(t('saved'));
    emit('saved');
    page.value = 1;
  }
}

// 监听实际失权响应。
watch(
  () => session.issue,
  (issue) => {
    if (issue) account.value = undefined;
    if (issue === 'denied') emit('denied');
  },
);
// 授权上下文撤回时释放表单和确认票据。
watch(canManage, (allowed) => {
  if (!allowed && account.value) session.reset('denied');
});
// 切换经办人或撤回维护资格时清理待办。
watch(
  () => props.access,
  (current, previous) => {
    if (
      !current.readable ||
      current.actor !== previous.actor ||
      (previous.writable && !current.writable)
    ) {
      session.reset('denied');
    }
  },
);
// 新的搜索从第一页开始。
watch(keyword, () => {
  page.value = 1;
});
onMounted(() => session.open(props.role));
onBeforeUnmount(() => session.reset());
</script>

<template>
  <!-- 切换页面后销毁抽屉，避免复用旧成员快照。 -->
  <Drawer
    :open="true"
    :title="t('title')"
    :width="account ? 600 : 520"
    :body-style="
      account
        ? { display: 'flex', flexDirection: 'column', overflow: 'hidden' }
        : undefined
    "
    :mask-closable="false"
    :closable="!business?.busy"
    :keyboard="!business?.busy"
    @close="emit('close')"
  >
    <!-- 复用用户页原表单，限定当前成员和角色，无需跳转或复制办理逻辑。 -->
    <section
      v-if="account && session.role && canManage"
      v-grant-layer
      class="flex min-h-0 flex-1 flex-col"
      data-testid="member-editor"
    >
      <h3 class="mb-4 break-words text-base font-semibold">
        {{ session.role.name }} · {{ label(account) }}
      </h3>
      <div
        v-if="session.role.code !== 'platform:admin' && !business?.impact"
        class="mb-3 text-sm"
      >
        <p class="text-muted-foreground">{{ t('inspectNote') }}</p>
        <Button
          v-if="permissions.accessCodes.includes('hcm:role:manage')"
          type="link"
          class="px-0"
          data-testid="check-access"
          @click="inspecting = true"
        >
          {{ t('inspectGrant') }}
        </Button>
        <AccessDrawer
          v-if="
            inspecting && permissions.accessCodes.includes('hcm:role:manage')
          "
          :actor="access.actor"
          :row="account"
          @close="inspecting = false"
        />
      </div>
      <div
        data-testid="member-form-scroll"
        class="min-h-0 flex-1 scroll-pb-6 overflow-y-auto overscroll-contain pr-2"
      >
        <UserBusiness
          :origin="origin"
          ref="business"
          :row="account"
          :roles="[session.role]"
          :focus-role="session.role"
          :can-assign="canManage"
          @denied="session.reset('denied')"
          @saved="completed"
          @cancel="account = undefined"
        />
      </div>
      <footer
        v-if="!business?.impact"
        data-testid="member-actions"
        class="bg-card sticky bottom-0 z-10 mt-4 flex shrink-0 justify-end gap-2 border-t py-3"
      >
        <Button
          data-testid="member-back"
          :disabled="business?.busy"
          @click="account = undefined"
        >
          {{ t('back') }}
        </Button>
        <Button
          type="primary"
          data-testid="member-preview"
          :disabled="
            !business?.sensitive ||
            business?.requiresScope ||
            business?.loading ||
            business?.busy
          "
          @click="business?.prepare()"
        >
          {{ t('preview') }}
        </Button>
      </footer>
    </section>
    <section v-else data-testid="role-members">
      <!-- 名称与已分配数量来自重新加载的角色。 -->
      <div class="mb-3 flex items-center justify-between gap-2">
        <h3 class="truncate text-lg font-medium">
          {{ session.role?.name ?? role.name }}
        </h3>
        <span
          v-if="session.role"
          class="text-muted-foreground shrink-0"
          data-testid="member-total"
        >
          {{ t('summary', { count: session.role.memberIds?.length ?? 0 }) }}
        </span>
      </div>
      <!-- 搜索仅作用于已授权候选，不上传人员关键词。 -->
      <div class="mb-3 flex gap-2">
        <Input
          v-model:value="keyword"
          data-testid="member-search"
          allow-clear
          :disabled="Boolean(session.pending)"
          :placeholder="t('search')"
        />
        <!-- 刷新会释放旧版本的变更。 -->
        <Button
          data-testid="member-refresh"
          :disabled="session.busy"
          @click="refresh"
        >
          {{ t('refresh') }}
        </Button>
      </div>
      <!-- 版本不一致时停止保存，保留冲突提示并允许重读。 -->
      <Alert
        v-if="session.issue"
        data-testid="member-error"
        type="warning"
        class="mb-3"
        show-icon
        :message="t(session.issue)"
      />
      <p v-else-if="session.role" class="text-muted-foreground mb-3 text-sm">
        {{ t(hint) }}
      </p>
      <Alert
        v-if="session.projected"
        data-testid="member-projection"
        class="mb-3"
        type="info"
        show-icon
        :message="
          t(canManage ? 'managed' : 'restricted', {
            name: label(session.projected),
          })
        "
      />
      <Button
        v-if="canManage && writable"
        type="link"
        size="small"
        class="mb-2"
        data-testid="member-directory"
        :disabled="!!session.pending || session.busy"
        @click="directoryOnly = !directoryOnly"
      >
        {{ t(directoryOnly ? 'directoryExit' : 'directoryCheck') }}
      </Button>
      <!-- 未取回数据前不显示空结果。 -->
      <Spin :spinning="session.busy">
        <Empty
          v-if="!session.busy && !session.issue && visible.length === 0"
          :description="t('empty')"
        />
        <!-- 只展示姓名与登录名，不能分配时保持实际勾选状态。 -->
        <div
          v-for="row in visible"
          :key="row.id"
          class="flex min-h-11 items-center justify-between gap-2 border-b py-2"
        >
          <span
            v-if="canManage && writable && !directoryOnly"
            class="min-w-0 break-words"
          >
            {{ label(row) }}
            <small
              v-if="session.checked(row)"
              class="text-muted-foreground ml-1"
            >
              {{ t('memberHint') }}
            </small>
          </span>
          <Checkbox
            v-show="!canManage || !writable || directoryOnly"
            :data-testid="`member-${row.id}`"
            :checked="session.checked(row)"
            :disabled="unavailable(row)"
            @change="toggle(row)"
          >
            {{ label(row) }}
          </Checkbox>
          <!-- 业务办理不通过目录勾选改变管理员身份。 -->
          <Button
            v-if="eligible(row) && !directoryOnly"
            size="small"
            type="link"
            :data-testid="`member-business-${row.id}`"
            @click="account = row"
          >
            {{
              t(
                session.role?.code === 'platform:admin'
                  ? 'admin'
                  : session.checked(row)
                    ? 'adjustGrant'
                    : 'newGrant',
              )
            }}
          </Button>
          <span v-else class="text-muted-foreground shrink-0 text-xs">{{
            note(row)
          }}</span>
        </div>
      </Spin>
      <!-- 确认前不允许切换到其它页，确保目标可查。 -->
      <Pagination
        v-if="matching.length > size"
        v-model:current="page"
        class="mt-4"
        :disabled="Boolean(session.pending)"
        :page-size="size"
        :show-size-changer="false"
        :total="matching.length"
        size="small"
      />
    </section>
    <template v-if="!account" #footer>
      <!-- 单次只更新一个账号的角色，不改动组织、岗位或其它角色。 -->
      <p
        v-if="session.pending"
        class="mb-2 break-words text-sm"
        data-testid="member-review"
      >
        {{
          t(session.pending.assign ? 'assign' : 'revoke', {
            name: label(session.pending.current),
          })
        }}
      </p>
      <!-- 放弃未确认的操作直接关闭。 -->
      <div class="flex justify-end gap-2">
        <Button data-testid="member-close" @click="emit('close')">
          {{ t('close') }}
        </Button>
        <!-- 冲突时不允许继续保存。 -->
        <Button
          v-if="writable && (!canManage || directoryOnly || session.pending)"
          type="primary"
          data-testid="member-save"
          :disabled="
            !session.pending ||
            session.busy ||
            Boolean(session.issue && session.issue !== 'retry')
          "
          @click="save"
        >
          <!-- 网络失败允许使用同一请求重试。 -->
          {{ t(session.issue === 'retry' ? 'resend' : 'save') }}
        </Button>
      </div>
    </template>
  </Drawer>
</template>
