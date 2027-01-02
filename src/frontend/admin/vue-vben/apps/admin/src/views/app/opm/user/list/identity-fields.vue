<script setup lang="ts">
// 身份、管理员和交接共用父级的原因与确认。子表单仅更新草稿。
import type { Intent } from './editor';

import type { UserEditor } from '#/api/composables/enterprise-users';

import { computed, onBeforeUnmount, ref } from 'vue';

import { $t, useI18n } from '@vben/locales';

import { Button, Checkbox, Input, Pagination, Select } from 'ant-design-vue';

import { listHcmAccountPeople } from '#/api/composables/hcm-accounts';
import { OsFacts, OsNotice, OsTimeline } from '#/components/os';
import { localTime } from '#/views/hcm/allocations/scope-form';

import { useWords } from '../../../directory/words';
import {
  directLink,
  identityActions,
  listedPerson,
  needsPerson,
} from './editor';
import { messages } from './editor-messages';

const props = defineProps<{ adminOnly?: boolean; view: UserEditor }>();
const emit = defineEmits<{ denied: []; link: [] }>();
const intent = defineModel<Intent>({ required: true });
const { t } = useI18n({ messages, useScope: 'local' });
const w = useWords();
const admin = computed(() => props.view.administrator);
const options = ref<{ label: string; value: string }[]>([]);
const page = ref(1);
const total = ref(0);
const loading = ref(false);
const failed = ref(false);
const term = ref('');
let sequence = 0;

// 仅展示最新核准查询结果，不接受手填人员键。
async function people(current = 1) {
  const token = ++sequence;
  loading.value = true;
  failed.value = false;
  try {
    const result = await listHcmAccountPeople({
      page: current,
      pageSize: 20,
      query: term.value.trim(),
    });
    if (token !== sequence) return;
    options.value = (result.items ?? []).flatMap(({ name, personKey }) =>
      name && personKey && personKey !== props.view.account?.personKey
        ? [{ label: `${name} · ${personKey}`, value: personKey }]
        : [],
    );
    total.value = Number(result.total ?? 0);
    page.value = current;
  } catch (error) {
    if (token !== sequence) return;
    if ([401, 403].includes(Number((error as { code?: number }).code)))
      emit('denied');
    options.value = [];
    failed.value = true;
  } finally {
    if (token === sequence) loading.value = false;
  }
}

// 切换身份动作时旧人员候选作废，禁止重用关联前的范围。
function identity(action: string) {
  sequence++;
  intent.value.identity = intent.value.identity === action ? '' : action;
  const picking = needsPerson(intent.value.identity);
  const listed = picking ? listedPerson(props.view) : '';
  intent.value.personKey = listed;
  intent.value.freshRoles = picking ? [] : undefined;
  term.value = '';
  options.value = [];
  if (picking && !listed) void people();
}

// 正常使用的账号都从这里去提交。开户时还没有账号，先说明次序。
const linkable = computed(() => props.view.account?.status === 'NORMAL');
// 直接对应的按钮写明对上谁，其余动作沿用原来的名称。
function actionLabel(action: string) {
  if (action !== 'BIND') return $t(`hcm.account.action.${action}`);
  return t(directLink(props.view) === 'first' ? 'directFirst' : 'directSole');
}
// 人已经固定时不再出现选人。
const fixed = computed(
  () => needsPerson(intent.value.identity) && !!listedPerson(props.view),
);

// 只按核准接口允许的动作显示管理员选择，管理员不走通用 roleIds。
function manage(action: string) {
  intent.value.admin = intent.value.admin === action ? '' : action;
  intent.value.from = '';
  intent.value.until =
    intent.value.admin === 'ADD' ? localTime(admin.value?.ceilingUntil) : '';
}
function date(value?: string) {
  return value ? new Date(value).toLocaleString() : w('none');
}
// 关联过谁，按关联时间排，没有结束的写至今。
const bindings = computed(() =>
  (props.view.bindings ?? []).map((item, key) => ({
    key,
    note: `${date(item.boundAt)} – ${
      item.endedAt ? date(item.endedAt) : t('ongoing')
    }`,
    text: item.personKey || w('unread'),
    time: item.boundAt ? new Date(item.boundAt).toLocaleDateString() : '',
  })),
);
// 停用、解除和换绑会断开登录并终止授权，选中时先说清。
const stopping = computed(() =>
  ['DISABLE', 'REBIND', 'UNBIND'].includes(intent.value.identity),
);
// 管理权限的几个期限。没有返回的期限不列。
const limits = computed(() =>
  [
    { key: 'actor', label: $t('hcm.admin.actorUntil'), at: 'actorUntil' },
    { key: 'gap', label: $t('hcm.admin.gap'), at: 'gapAt' },
  ].flatMap(({ at, ...row }) => {
    const value = admin.value?.[at as 'actorUntil' | 'gapAt'];
    return value ? [{ ...row, value: date(value) }] : [];
  }),
);
// 离开后丢弃还没回来的查询。
onBeforeUnmount(() => {
  sequence++;
});
</script>
<template>
  <section v-if="!adminOnly" class="identity">
    <h3>{{ t('identity') }}</h3>
    <p>
      {{ $t('hcm.account.personKey') }} ·
      {{ view.account?.personKey || $t('hcm.account.unbound') }}
    </p>
    <details v-if="view.bindings?.length" data-testid="user-bindings">
      <summary>{{ t('history') }}</summary>
      <OsTimeline :label="t('history')" :rows="bindings" />
    </details>
    <!-- 对应员工和换人在单独的页面提交，由另一位系统管理员核对。 -->
    <OsNotice v-if="!view.account" data-testid="link-later">
      {{ t('linkLater') }}
    </OsNotice>
    <div v-else class="identity-actions">
      <Button v-if="linkable" data-testid="link-open" @click="emit('link')">
        {{ t(view.account.personKey ? 'linkChange' : 'linkFirst') }}
      </Button>
      <Button
        v-for="item in identityActions(view)"
        :key="item"
        :data-identity="item"
        :type="intent.identity === item ? 'primary' : 'default'"
        :disabled="Boolean(intent.admin || intent.allocations.length > 0)"
        @click="identity(item)"
      >
        {{ actionLabel(item) }}
      </Button>
    </div>
    <OsNotice v-if="fixed" data-testid="link-direct" kind="warn">
      {{ t('directNote', { name: admin?.personName || t('directName') }) }}
    </OsNotice>
    <OsNotice v-if="stopping" data-testid="identity-stop" kind="warn">
      {{ w(`user.stop.${intent.identity}`) }}
    </OsNotice>
    <!-- 同名人员以服务端稳定标识区分，分页只查当前账套。 -->
    <template v-if="needsPerson(intent.identity) && !fixed">
      <div class="identity-search">
        <Input
          v-model:value="term"
          data-testid="user-person-search"
          :placeholder="$t('hcm.account.picker')"
          @press-enter="people()"
        />
        <Button :loading="loading" @click="people()">
          {{ $t('hcm.account.refresh') }}
        </Button>
      </div>
      <Select
        v-model:value="intent.personKey"
        data-testid="user-person"
        :loading="loading"
        :options="options"
        :disabled="intent.allocations.length > 0"
        :placeholder="$t('hcm.account.personKey')"
        :not-found-content="$t('hcm.account.unverified')"
      />
      <Pagination
        v-if="total > 20"
        size="small"
        :total="total"
        :page-size="20"
        :current="page"
        :show-size-changer="false"
        @change="people"
      />
      <OsNotice v-if="failed" kind="bad">
        {{ $t('hcm.account.loadFailed') }}
      </OsNotice>
    </template>
    <OsNotice v-if="intent.identity === 'ENABLE'">
      {{ $t('hcm.account.enableNotice') }}
    </OsNotice>
  </section>
  <!-- 交接选择的是接替人，既有时段与未来缺口必须同屏可核对。 -->
  <section v-if="admin" class="identity" data-testid="user-admin">
    <h3>{{ $t('hcm.admin.title') }} · {{ admin.bookName }}</h3>
    <OsFacts v-if="limits.length > 0" :rows="limits" />
    <p v-for="(item, index) in admin.windows" :key="index">
      {{ t('admin') }} · {{ date(item.from) }} – {{ date(item.until) }}
    </p>
    <p v-if="admin.self" class="identity-note">
      {{ $t('hcm.admin.self') }}
    </p>
    <div v-else class="identity-actions">
      <Checkbox
        v-if="admin.actions?.includes('ADD')"
        data-admin="ADD"
        :checked="intent.admin === 'ADD'"
        :disabled="Boolean(intent.identity)"
        @change="manage('ADD')"
      >
        {{ t('admin') }}
      </Checkbox>
      <Button
        v-for="action in admin.actions?.filter((a) =>
          ['REMOVE', 'HANDOVER'].includes(a),
        )"
        :key="action"
        :data-admin="action"
        :type="intent.admin === action ? 'primary' : 'default'"
        :disabled="Boolean(intent.identity)"
        @click="manage(action)"
      >
        {{ $t(`hcm.admin.${action}`) }}
      </Button>
      <p v-if="!admin.actions?.length" class="identity-note">
        {{ $t('hcm.admin.ineligible') }}
      </p>
    </div>
    <template v-if="intent.admin">
      <OsNotice :kind="intent.admin === 'ADD' ? 'note' : 'warn'">
        {{ $t(`hcm.admin.help${intent.admin}`) }}
      </OsNotice>
      <p v-if="intent.admin === 'ADD'">
        {{ $t('hcm.admin.limit') }} · {{ date(admin.ceilingUntil) }}
      </p>
      <div class="identity-field">
        <label for="admin-from">{{ $t('hcm.admin.from') }}</label>
        <p class="identity-note">
          {{ $t('hcm.scope.optional') }}
        </p>
        <Input
          id="admin-from"
          v-model:value="intent.from"
          data-testid="admin-from"
          type="datetime-local"
          step="1"
        />
      </div>
      <div v-if="intent.admin === 'ADD'" class="identity-field">
        <label for="admin-until">{{ $t('hcm.admin.until') }}</label>
        <Input
          id="admin-until"
          v-model:value="intent.until"
          data-testid="admin-until"
          type="datetime-local"
          step="1"
        />
      </div>
    </template>
  </section>
</template>
<style scoped>
.identity {
  display: grid;
  gap: var(--os-s3);
  padding: var(--os-s4) 0;
  border-top: var(--os-bw) solid var(--os-line);

  & > h3 {
    margin: 0;
    font-weight: var(--os-w-bold);
  }

  & summary {
    min-height: 28px;
    font-size: var(--os-t-sm);
    cursor: pointer;

    @media (width <= 760px) {
      min-height: 44px;
      line-height: 44px;
    }
  }
}

/* 几个动作放不下时换行。 */
.identity-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  align-items: center;
}

/* 查找框占满，按钮保持原宽。 */
.identity-search {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: var(--os-s2);
}

.identity-field {
  display: grid;
  gap: var(--os-s1);
}

.identity-note {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}
</style>
