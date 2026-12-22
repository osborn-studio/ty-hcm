<script setup lang="ts">
// 身份、管理员和交接共用父级的原因与确认。子表单仅更新草稿。
import type { Intent } from './editor';

import type { UserEditor } from '#/api/composables/enterprise-users';

import { computed, onBeforeUnmount, ref } from 'vue';

import { $t, useI18n } from '@vben/locales';

import {
  Alert,
  Button,
  Checkbox,
  Input,
  Pagination,
  Select,
} from 'ant-design-vue';

import { listHcmAccountPeople } from '#/api/composables/hcm-accounts';
import { localTime } from '#/views/hcm/allocations/scope-form';

import { identityActions, needsPerson } from './editor';
import { messages } from './editor-messages';

const props = defineProps<{ adminOnly?: boolean; view: UserEditor }>();
const emit = defineEmits<{ denied: [] }>();
const intent = defineModel<Intent>({ required: true });
const { t } = useI18n({ messages, useScope: 'local' });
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
  intent.value.personKey = '';
  intent.value.freshRoles = needsPerson(intent.value.identity) ? [] : undefined;
  term.value = '';
  options.value = [];
  if (needsPerson(intent.value.identity)) void people();
}

// 只按核准接口允许的动作显示管理员选择，管理员不走通用 roleIds。
function manage(action: string) {
  intent.value.admin = intent.value.admin === action ? '' : action;
  intent.value.from = '';
  intent.value.until =
    intent.value.admin === 'ADD' ? localTime(admin.value?.ceilingUntil) : '';
}
function date(value?: string) {
  return value ? new Date(value).toLocaleString() : '—';
}
onBeforeUnmount(() => {
  sequence++;
});
</script>
<template>
  <section v-if="!adminOnly" class="space-y-3 border-t py-4">
    <h3 class="font-medium">{{ t('identity') }}</h3>
    <p>
      {{ $t('hcm.account.personKey') }} ·
      {{ view.account?.personKey || $t('hcm.account.unbound') }}
    </p>
    <details v-if="view.bindings?.length" data-testid="user-bindings">
      <summary class="cursor-pointer text-sm">{{ t('history') }}</summary>
      <p
        v-for="(item, index) in view.bindings"
        :key="index"
        class="text-muted-foreground py-1 text-sm"
      >
        {{ item.personKey }} · {{ date(item.boundAt) }} –
        {{ item.endedAt ? date(item.endedAt) : t('ongoing') }}
      </p>
    </details>
    <div class="flex flex-wrap gap-2">
      <Button
        v-for="item in identityActions(view)"
        :key="item"
        :data-identity="item"
        :type="intent.identity === item ? 'primary' : 'default'"
        :danger="item === 'DISABLE' || item === 'UNBIND'"
        :disabled="Boolean(intent.admin || intent.allocations.length > 0)"
        @click="identity(item)"
      >
        {{ $t(`hcm.account.action.${item}`) }}
      </Button>
    </div>
    <!-- 同名人员以服务端稳定标识区分，分页只查当前账套。 -->
    <template v-if="needsPerson(intent.identity)">
      <div class="flex gap-2">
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
        class="w-full"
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
      <Alert
        v-if="failed"
        type="warning"
        :message="$t('hcm.account.loadFailed')"
      />
    </template>
    <p
      v-if="intent.identity === 'ENABLE'"
      class="text-muted-foreground text-sm"
    >
      {{ $t('hcm.account.enableNotice') }}
    </p>
  </section>
  <!-- 交接选择的是接替人，既有时段与未来缺口必须同屏可核对。 -->
  <section
    v-if="admin"
    class="space-y-3 border-t py-4"
    data-testid="user-admin"
  >
    <h3 class="font-medium">
      {{ $t('hcm.admin.title') }} · {{ admin.bookName }}
    </h3>
    <p v-if="admin.actorUntil">
      {{ $t('hcm.admin.actorUntil') }} {{ date(admin.actorUntil) }}
    </p>
    <p v-if="admin.gapAt">{{ $t('hcm.admin.gap') }} {{ date(admin.gapAt) }}</p>
    <p v-for="(item, index) in admin.windows" :key="index">
      {{ t('admin') }} · {{ date(item.from) }} – {{ date(item.until) }}
    </p>
    <p v-if="admin.self" class="text-muted-foreground text-sm">
      {{ $t('hcm.admin.self') }}
    </p>
    <div v-else class="flex flex-wrap gap-2">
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
        :danger="action === 'REMOVE'"
        :type="intent.admin === action ? 'primary' : 'default'"
        :disabled="Boolean(intent.identity)"
        @click="manage(action)"
      >
        {{ $t(`hcm.admin.${action}`) }}
      </Button>
      <p v-if="!admin.actions?.length" class="text-muted-foreground text-sm">
        {{ $t('hcm.admin.ineligible') }}
      </p>
    </div>
    <template v-if="intent.admin">
      <Alert type="info" :message="$t(`hcm.admin.help${intent.admin}`)" />
      <p v-if="intent.admin === 'ADD'">
        {{ $t('hcm.admin.limit') }} · {{ date(admin.ceilingUntil) }}
      </p>
      <div class="block">
        <label for="admin-from">{{ $t('hcm.admin.from') }}</label>
        <p class="text-muted-foreground text-xs">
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
      <div v-if="intent.admin === 'ADD'" class="block">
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
