<script setup lang="ts">
// 嵌入原 Holo 角色目录。惟有模板服务能提供跨账套的可授项、历史和核准版本。
import type { Row } from '../../directory/model';
import type { DefinitionAction } from './definitions';
import type { TemplateAction } from './template';

import type { HcmRole } from '#/api';
import type { RoleTemplate } from '#/api/composables/enterprise-roles';

import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  shallowRef,
  watch,
} from 'vue';

import { $t, useI18n } from '@vben/locales';

import { Button, Drawer, message } from 'ant-design-vue';

import { enterpriseRoles } from '#/api/composables/enterprise-roles';
import { OsNotice, OsState, OsStatus } from '#/components/os';

import DrawerDiscard from '../../directory/drawer-discard.vue';
import {
  closeDecision,
  focusFirst,
  useDrawerKeys,
} from '../../directory/drawer-layer';
import DefinitionEditor from './definition-editor.vue';
import { messages } from './definition-messages';
import { lifecycle } from './definitions';
import RoleHistory from './role-history.vue';
import RuleText from './rule-text.vue';
import StewardPanel from './steward-panel.vue';
import { canPublish } from './template';
import TemplateEditor from './template-editor.vue';

const props = defineProps<{
  directory?: Row;
  permissions?: Row[];
  row?: HcmRole;
  showMembers?: boolean;
  writable: boolean;
}>();
const emit = defineEmits<{ close: []; denied: []; members: []; saved: [] }>();
const { t } = useI18n({ messages, useScope: 'local' });
const data = shallowRef<RoleTemplate>();
const source = shallowRef<RoleTemplate>();
const action = ref<DefinitionAction | undefined>(
  props.row ? undefined : 'CREATE',
);
const mode = ref<TemplateAction>();
// 模板需逐账套核准。模板权限收回不能把原先有权读取的 Holo 目录清空。
const role = computed(() => data.value?.role ?? props.row);
const actions = computed(() =>
  role.value ? lifecycle(role.value, props.writable) : [],
);
// 仅说明已核对的有效目录能力，无法读取的权限不计为零。
const administrator = computed(
  () => role.value?.code === 'platform:admin' && role.value?.kind === 'PRESET',
);
const baseNames = computed(
  () =>
    props.permissions
      ?.filter(
        (p) =>
          p.id &&
          p.name &&
          p.status === 'ON' &&
          props.directory?.permissionIds?.includes(p.id),
      )
      .map((p) => p.name) ?? [],
);
const loading = ref(false);
const issue = ref('');
let sequence = 0;
const childBusy = ref(false);
const childDirty = ref(false);
const confirming = ref(false);
const workspace = ref<HTMLElement>();
let priorFocus: HTMLElement | null = null;

// 关闭只保护当前编辑子件；详情和未改表单维持原直接退出。
function requestClose() {
  const decision = closeDecision({
    busy: childBusy.value,
    candidate: false,
    confirming: confirming.value,
    dirty: childDirty.value,
  });
  if (['blocked', 'candidate', 'continue'].includes(decision)) return;
  if (decision === 'confirm') {
    priorFocus = document.activeElement as HTMLElement | null;
    confirming.value = true;
    return;
  }
  emit('close');
}

// 继续编辑恢复原焦点，明确放弃才释放父子草稿。
function continueEdit() {
  confirming.value = false;
  void nextTick(() => priorFocus?.focus());
}
function discard() {
  confirming.value = false;
  childDirty.value = false;
  emit('close');
}
// 活动层以真实容器为界，确认层有自己的按键处理。
useDrawerKeys(workspace, confirming, requestClose);
watch([action, mode], () => {
  childDirty.value = false;
  confirming.value = false;
});

// 异步载入详情和切换编辑表单后，焦点跟随实际内容。
watch([loading, action, mode], async () => {
  await nextTick();
  if (!loading.value && workspace.value) focusFirst(workspace.value);
});

// 每次进入详情和新草稿时回读。绝不将原目录版本作为业务版本。
async function read(row: HcmRole, original?: HcmRole) {
  const current = ++sequence;
  loading.value = true;
  issue.value = '';
  try {
    // 创建草稿会推进企业授权版本。复制时必须同时重取目标和来源修订。
    const [result, updated] = await Promise.all([
      enterpriseRoles.ReadTemplate({ roleId: row.id }),
      original
        ? enterpriseRoles.ReadTemplate({ roleId: original.id })
        : undefined,
    ]);
    if (current !== sequence) return;
    if (
      !row.id ||
      row.id !== result.role?.id ||
      !result.revision ||
      !result.role.version
    ) {
      issue.value = 'stale';
      return;
    }
    if (
      original &&
      (!updated?.revision ||
        updated.role?.id !== original.id ||
        updated.role?.state !== 'ENABLED')
    ) {
      issue.value = 'stale';
      return;
    }
    if (updated) source.value = updated;
    data.value = result;
  } catch (error) {
    if (current !== sequence) return;
    const code = Number((error as { code?: number })?.code);
    switch (code) {
      case 401: {
        emit('denied');
        break;
      }
      case 403: {
        issue.value = 'templateDenied';
        break;
      }
      case 404: {
        issue.value = 'roleHidden';
        break;
      }
      default: {
        issue.value = code === 409 ? 'stale' : 'failed';
      }
    }
  } finally {
    if (current === sequence) loading.value = false;
  }
}

// 对已验证的来源发起独立创建，不预填新编码与名称。
function copy() {
  source.value = data.value;
  action.value = 'CREATE';
}

// 确认后关闭已完成的会话，列表以服务端结果刷新。
function finish() {
  message.success(t('saved'));
  emit('close');
  emit('saved');
}

// 创建成功后留在同一抽屉，重新取得目标草稿，明确第二步仍需授权确认。
async function created(row: HcmRole) {
  if (!source.value) return finish();
  action.value = undefined;
  data.value = undefined;
  emit('saved');
  await read(row, source.value.role);
  if (data.value) mode.value = 'COPY';
}

onMounted(() => {
  if (props.row) void read(props.row);
});
onBeforeUnmount(() => {
  sequence++;
});
</script>
<template>
  <Drawer
    :open="true"
    :width="480"
    :title="t(row ? 'roleDetail' : 'CREATE')"
    :mask-closable="false"
    :keyboard="false"
    :autofocus="false"
    @close="requestClose"
  >
    <section
      ref="workspace"
      class="role-workspace relative"
      data-testid="role-workspace"
    >
      <OsState v-if="loading" kind="loading" />
      <OsNotice
        v-else-if="
          issue && (!role || !['templateDenied', 'failed'].includes(issue))
        "
        kind="bad"
      >
        {{ t(issue) }}
      </OsNotice>
      <DefinitionEditor
        v-else-if="action && writable"
        :action="action"
        :row="action === 'CREATE' ? undefined : role"
        :source="source?.role"
        @saved="created"
        @denied="emit('denied')"
        @cancel="requestClose"
        @dirty="childDirty = $event"
        @busy="childBusy = $event"
      />
      <TemplateEditor
        v-else-if="mode && data && writable"
        :target="data"
        :action="mode"
        :source="source"
        @saved="finish"
        @denied="emit('denied')"
        @cancel="requestClose"
        @dirty="childDirty = $event"
        @busy="childBusy = $event"
      />
      <!-- 详情和历史只依赖当前授权内的模板，不根据角色名称决定权限。 -->
      <template v-else-if="role">
        <h2 class="role-title">{{ role.name }}</h2>
        <p class="role-meta">
          <span>{{ t(role.kind ?? 'readonly') }}</span>
          <OsStatus :kind="role.state === 'ENABLED' ? 'good' : 'note'">
            {{ t(role.state ?? 'readonly') }}
          </OsStatus>
        </p>
        <p class="role-about">{{ role.description || $t('os.none') }}</p>
        <details
          v-if="writable"
          class="access-more"
          data-testid="role-advanced"
        >
          <summary>{{ t('advanced') }}</summary>
          <p class="access-hint break-all">{{ t('code') }} · {{ role.code }}</p>
        </details>
        <div v-if="data && writable" class="mt-3 flex flex-wrap gap-2">
          <Button
            v-for="item in actions"
            :key="item"
            :data-role-action="item"
            :danger="['DELETE', 'DISABLE', 'ARCHIVE'].includes(item)"
            @click="action = item"
          >
            {{ t(item) }}
          </Button>
          <Button
            v-if="role.state === 'ENABLED'"
            data-role-action="COPY"
            @click="copy"
          >
            {{ t('COPY') }}
          </Button>
        </div>
        <!-- 业务权限：每条写能做什么、能看谁、到什么时候。 -->
        <section v-if="!data" class="role-part">
          <h3>{{ t('heading') }}</h3>
          <OsNotice class="mt-2" kind="warn">
            <span data-testid="template-error">{{ t(issue) }}</span>
            <template v-if="issue === 'failed' && row" #action>
              <Button data-testid="template-retry" @click="read(row)">
                {{ t('readAgain') }}
              </Button>
            </template>
          </OsNotice>
        </section>
        <section v-else class="role-part space-y-2">
          <div class="role-part-head">
            <h3>{{ t('heading') }}</h3>
            <div class="flex flex-wrap gap-2">
              <Button
                v-if="canPublish('RESTORE', data, writable)"
                data-role-action="RESTORE"
                @click="mode = 'RESTORE'"
              >
                {{ t('RESTORE') }}
              </Button>
              <Button
                v-if="canPublish('EDIT', data, writable)"
                type="primary"
                data-role-action="TEMPLATE"
                @click="mode = 'EDIT'"
              >
                {{ t('TEMPLATE') }}
              </Button>
            </div>
          </div>
          <RuleText
            v-for="(rule, index) in data.current"
            :key="index"
            :rule="rule"
            :target="data"
          />
          <p v-if="!data.current?.length">
            {{
              data.catalogs?.length
                ? t(administrator ? 'extraEmpty' : 'emptyRules')
                : t('emptyCatalog')
            }}
          </p>
          <p class="access-hint">{{ t('capNote') }}</p>
          <p class="access-hint">
            {{
              data.defaultVersion
                ? t('approved', { n: data.defaultVersion })
                : t('noDefault')
            }}
          </p>
        </section>
        <section class="role-part space-y-2" data-testid="role-base">
          <h3>{{ t('baseSection') }}</h3>
          <p v-if="administrator">{{ t('baseAdmin') }}</p>
          <p v-else-if="!directory?.version">{{ t('baseMissing') }}</p>
          <p v-else-if="!permissions">{{ t('baseNoAccess') }}</p>
          <p v-else-if="!directory.permissionIds?.length">
            {{ t('baseEmpty') }}
          </p>
          <template v-else>
            <ul class="role-names">
              <li v-for="(name, index) in baseNames" :key="index">
                {{ name }}
              </li>
            </ul>
            <p v-if="baseNames.length !== directory.permissionIds.length">
              {{ t('baseUnresolved') }}
            </p>
          </template>
        </section>
        <section class="role-part space-y-2">
          <div class="role-part-head">
            <h3>{{ t('memberSection') }}</h3>
            <Button
              v-if="showMembers"
              data-testid="role-show-members"
              @click="emit('members')"
            >
              {{ t('memberDetail') }}
            </Button>
          </div>
          <p>
            {{
              showMembers
                ? t('memberCountHint', {
                    count: directory?.memberIds?.length ?? 0,
                  })
                : t('memberUnavailable')
            }}
          </p>
          <p class="access-hint">{{ $t('osAccess.role.union') }}</p>
        </section>
        <StewardPanel v-if="administrator" class="role-part" />
        <section v-if="data" class="role-part space-y-2">
          <h3>{{ t('history') }}</h3>
          <RoleHistory :data="data" />
        </section>
      </template>
      <DrawerDiscard
        :open="confirming"
        @continue="continueEdit"
        @discard="discard"
      />
    </section>
  </Drawer>
</template>
<style scoped src="../../access/access.css"></style>
<style scoped src="./role.css"></style>
<style scoped>
.role-workspace {
  line-height: var(--os-lh);
}

.role-workspace p {
  margin: 0;
  overflow-wrap: anywhere;
}

/* 来源和状态紧跟名字，职责说明另起一行。 */
.role-meta {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2) var(--os-s3);
  align-items: center;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.role-workspace .role-about {
  margin-top: var(--os-s2);
  white-space: pre-wrap;
}

/* 权限名称逐条列，不靠底色区分。 */
.role-names {
  padding-left: var(--os-s4);
  margin: 0;
  list-style: disc;
}
</style>
