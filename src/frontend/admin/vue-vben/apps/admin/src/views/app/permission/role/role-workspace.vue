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

import { useI18n } from '@vben/locales';

import {
  Alert,
  Button,
  Collapse,
  Drawer,
  message,
  Spin,
  Tag,
} from 'ant-design-vue';

import { enterpriseRoles } from '#/api/composables/enterprise-roles';

import DrawerDiscard from '../../directory/drawer-discard.vue';
import {
  closeDecision,
  focusFirst,
  useDrawerKeys,
} from '../../directory/drawer-layer';
import DefinitionEditor from './definition-editor.vue';
import { messages } from './definition-messages';
import { lifecycle } from './definitions';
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
    :width="640"
    :title="t(row ? 'roleDetail' : 'CREATE')"
    :mask-closable="false"
    :keyboard="false"
    :autofocus="false"
    @close="requestClose"
  >
    <section ref="workspace" class="relative" data-testid="role-workspace">
      <Spin v-if="loading" />
      <Alert
        v-else-if="
          issue && (!role || !['templateDenied', 'failed'].includes(issue))
        "
        type="warning"
        show-icon
        :message="t(issue)"
      />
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
        <div class="flex flex-wrap items-center gap-2">
          <h3 class="mr-1 break-words text-lg font-semibold">
            {{ role.name }}
          </h3>
          <Tag>{{ t(role.kind ?? 'readonly') }}</Tag>
          <Tag :color="role.state === 'ENABLED' ? 'green' : 'default'">
            {{ t(role.state ?? 'readonly') }}
          </Tag>
        </div>
        <details
          v-if="writable"
          class="text-muted-foreground mt-3 break-all text-sm"
          data-testid="role-advanced"
        >
          <summary class="cursor-pointer">{{ t('advanced') }}</summary>
          <p class="mt-2">{{ t('code') }} · {{ role.code }}</p>
        </details>
        <p class="my-4 whitespace-pre-wrap break-words">
          {{ role.description || '—' }}
        </p>
        <section
          data-testid="role-base"
          class="mb-5 space-y-2 rounded-lg border p-4"
        >
          <h4 class="font-semibold">{{ t('baseSection') }}</h4>
          <p v-if="administrator">{{ t('baseAdmin') }}</p>
          <p v-else-if="!directory?.version">{{ t('baseMissing') }}</p>
          <p v-else-if="!permissions">{{ t('baseNoAccess') }}</p>
          <p v-else-if="!directory.permissionIds?.length">
            {{ t('baseEmpty') }}
          </p>
          <template v-else>
            <div class="flex flex-wrap gap-1">
              <Tag v-for="(name, index) in baseNames" :key="index">
                {{ name }}
              </Tag>
            </div>
            <p v-if="baseNames.length !== directory.permissionIds.length">
              {{ t('baseUnresolved') }}
            </p>
          </template>
        </section>
        <StewardPanel v-if="administrator" />
        <div v-if="data && writable" class="mb-6 flex flex-wrap gap-2">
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
        <section v-if="!data" class="space-y-3 border-t pt-5">
          <h4 class="font-semibold">{{ t('heading') }}</h4>
          <Alert
            type="warning"
            show-icon
            :message="t(issue)"
            data-testid="template-error"
          />
        </section>
        <template v-else>
          <div
            class="flex flex-wrap items-center justify-between gap-2 border-t pt-5"
          >
            <h4 class="text-base font-semibold">{{ t('heading') }}</h4>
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
          <p class="text-muted-foreground my-2 text-sm">
            {{
              data.defaultVersion
                ? t('approved', { n: data.defaultVersion })
                : t('noDefault')
            }}
          </p>
          <div class="my-3 divide-y rounded-lg border px-3 py-2">
            <RuleText
              v-for="(rule, index) in data.current"
              :key="index"
              :rule="rule"
              :target="data"
            />
            <p
              v-if="!data.current?.length"
              class="text-muted-foreground py-3 text-center"
            >
              {{
                data.catalogs?.length
                  ? t(administrator ? 'extraEmpty' : 'emptyRules')
                  : t('emptyCatalog')
              }}
            </p>
          </div>
          <p class="text-muted-foreground text-sm">{{ t('capNote') }}</p>
        </template>
        <section class="mt-5 space-y-2 border-y py-4">
          <div class="flex items-center justify-between gap-2">
            <h4 class="font-semibold">{{ t('memberSection') }}</h4>
            <Button
              v-if="showMembers"
              data-testid="role-show-members"
              @click="emit('members')"
            >
              {{ t('memberDetail') }}
            </Button>
          </div>
          <p class="text-muted-foreground text-sm">
            {{
              showMembers
                ? t('memberCountHint', {
                    count: directory?.memberIds?.length ?? 0,
                  })
                : t('memberUnavailable')
            }}
          </p>
        </section>
        <template v-if="data">
          <!-- 历史修订仅可回看，不能把曾经发布的版本当成审批模板。 -->
          <h4 class="mb-3 mt-6 font-semibold">{{ t('history') }}</h4>
          <p v-if="!data.history?.length" class="text-muted-foreground">
            {{ t('noHistory') }}
          </p>
          <Collapse v-else data-testid="role-history">
            <Collapse.Panel
              v-for="(item, index) in data.history"
              :key="index"
              :header="
                [
                  t('version', { n: item.version }),
                  item.action === 'EDIT'
                    ? t('templateEdit')
                    : t(item.action || 'heading'),
                  item.at ? new Date(item.at).toLocaleString() : '',
                ].join(' · ')
              "
            >
              <p class="mb-2 break-words">{{ item.reason || '—' }}</p>
              <RuleText
                v-for="(rule, n) in item.rules"
                :key="n"
                :rule="rule"
                :target="data"
              />
              <p v-if="!item.rules?.length">{{ t('emptyRules') }}</p>
            </Collapse.Panel>
          </Collapse>
        </template>
      </template>
      <DrawerDiscard
        :open="confirming"
        @continue="continueEdit"
        @discard="discard"
      />
    </section>
  </Drawer>
</template>
