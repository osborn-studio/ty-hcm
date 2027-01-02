<script setup lang="ts">
// 每次挂载仅办理一个账号动作。未确认的输入仅存在于当前抽屉。
import type { AccountAction, AccountFields } from './account-form';

import type { HcmAccount, HcmAccountImpact } from '#/api';

import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue';

import { $t } from '@vben/locales';

import {
  InputSearch as AInputSearch,
  Pagination as APagination,
} from 'ant-design-vue';

import { useHcmAccounts } from '#/api';
import { OsNotice } from '#/components/os';
import { encryptPassword } from '#/stores/password';

import AccountEditor from './account-editor.vue';
import { checkForm, cleanFields } from './account-form';
import { freezeAccount, stillCurrent } from './account-session';
import AccountSummary from './account-summary.vue';

const props = defineProps<{
  /** 办理的原始动作。 */
  action: AccountAction;
  /** 账号详情以打开抽屉后的回读为准。 */
  row?: HcmAccount;
}>();
const emit = defineEmits<{
  /** 关闭本次编辑。 */
  cancel: [];
  /** 失权时由父组件处理管理入口。 */
  denied: [code: number];
  /** 受理结果用于回读。 */
  saved: [id: number];
}>();
const { preview, change, people } = useHcmAccounts();
type CandidatePage = Awaited<ReturnType<typeof people.mutateAsync>>;
const pending = ref(false);
const failure = ref('');
const draft = ref<AccountFields>(cleanFields(props.action, {}));
const impact = ref<HcmAccountImpact>();
const review = ref<ReturnType<typeof freezeAccount>>();
const linking = computed(() => ['BIND', 'REBIND'].includes(props.action));
const options = reactive<{ label: string; value: string }[]>([]);
const term = ref('');
const page = ref(1);
const total = ref(0);
const loading = ref(false);
let active = true;
let sequence = 0;

/** 当前会话失权时只通知父组件，其他错误继续按原分类显示。 */
function denyAccess(code?: number) {
  if (code !== 401 && code !== 403) return false;
  emit('denied', code);
  return true;
}

/** 失权、冲突和暂时不可用分开处理，不将服务器原始信息插入页面。 */
function rejected(error: unknown, confirmation = false) {
  if (!active) return;
  const { code, reason } = (error ?? {}) as { code?: number; reason?: string };
  if (denyAccess(code)) return;
  if (code === 404) {
    failure.value = 'missing';
    return;
  }
  if (reason === 'ACCOUNT_LAST_ADMIN') {
    failure.value = 'lastAdmin';
    return;
  }
  if (code === 409) {
    failure.value = 'stale';
    return;
  }
  failure.value = confirmation ? 'retry' : 'failed';
}

/** 仅用本次最新响应更新候选分页，人员标识同时作为显示值和提交值。 */
function updateCandidates(next: number, list: CandidatePage) {
  const rows = (list.items ?? []).flatMap(({ name, personKey }) =>
    personKey && name
      ? [{ label: `${name} · ${personKey}`, value: personKey }]
      : [],
  );
  options.splice(0, options.length, ...rows);
  page.value = next;
  total.value = Number(list.total ?? 0);
}

/** 旧请求失败不清空新查询的候选结果。 */
function rejectCandidates(current: number, error: unknown) {
  if (current !== sequence) return;
  options.splice(0);
  rejected(error);
}

/** 仅在当前抽屉中从后端按页查询核准人员。用原数组更新下拉选项以保留原因草稿。 */
async function candidates(next: number) {
  const current = ++sequence;
  loading.value = true;
  failure.value = '';
  try {
    const list = await people.mutateAsync({
      page: next,
      pageSize: 20,
      query: term.value.trim(),
    });
    if (!active || current !== sequence) return;
    updateCandidates(next, list);
  } catch (error) {
    rejectCandidates(current, error);
  } finally {
    if (current === sequence) loading.value = false;
  }
}

/** 加密口令只用于本次预览请求，不传入确认对象。 */
function buildPreview(input: AccountFields) {
  const fields = cleanFields(props.action, input);
  draft.value = fields;
  return {
    ...fields,
    action: props.action,
    id: props.row?.id ?? 0,
    expectedVersion: props.row?.version ?? '0',
    requestKey: crypto.randomUUID(),
    password:
      props.action === 'CREATE' ? encryptPassword(fields.password) : undefined,
  };
}

/** 预览前复核页面状态和表单，校验失败仍保留当前输入。 */
function previewReady(input: AccountFields) {
  if (pending.value || !active || loading.value) return false;
  const invalid = checkForm(props.action, input, props.row?.personKey);
  if (!invalid) return true;
  failure.value = `invalid.${invalid}`;
  return false;
}

/** 只展示服务端返回完整且与当前命令匹配的预览。 */
function updateImpact(
  command: ReturnType<typeof buildPreview>,
  result: HcmAccountImpact,
) {
  review.value = freezeAccount(command, result);
  if (!review.value) {
    failure.value = 'invalidImpact';
    return;
  }
  impact.value = result;
}

/** 预览失败时保留仍获权的表单。 */
async function showImpact(input: AccountFields) {
  if (!previewReady(input)) return;
  pending.value = true;
  failure.value = '';
  try {
    const command = buildPreview(input);
    const result = await preview.mutateAsync(command);
    if (!active) return;
    updateImpact(command, result);
  } catch (error) {
    rejected(error);
  } finally {
    preview.reset();
    pending.value = false;
  }
}

/** 仅在票据有效且没有进行中请求时返回原确认命令。 */
function submitCommand() {
  if (!active || pending.value || !review.value) return;
  if (stillCurrent(review.value)) return review.value.command;
  failure.value = 'expired';
}

/** 确认失败保留同一票据和请求标识，禁止自动重发。 */
async function submit() {
  const command = submitCommand();
  if (!command) return;
  pending.value = true;
  failure.value = '';
  try {
    const result = await change.mutateAsync(command);
    if (!active) return;
    if (!result.id) {
      failure.value = 'retry';
      return;
    }
    emit('saved', result.id);
  } catch (error) {
    rejected(error, true);
  } finally {
    change.reset();
    pending.value = false;
  }
}

/** 返回编辑后必须重新预览。 */
function back() {
  impact.value = undefined;
  review.value = undefined;
  failure.value = '';
}

onMounted(() => {
  if (linking.value) void candidates(1);
});
onBeforeUnmount(() => {
  active = false;
  sequence++;
  draft.value = cleanFields(props.action, {});
  options.splice(0);
  back();
});
</script>
<template>
  <section class="account-flow">
    <OsNotice v-if="failure" kind="bad">
      {{ $t(`hcm.account.${failure}`) }}
    </OsNotice>
    <!-- 复核时带上打开抽屉时的账号，用来写出现在的状态。 -->
    <AccountSummary
      v-if="impact"
      :impact="impact"
      :reason="draft.reason"
      :row="row"
      :pending="pending"
      :invalid="['expired', 'stale', 'missing', 'lastAdmin'].includes(failure)"
      @confirm="submit"
      @cancel="emit('cancel')"
      @back="back"
    />
    <template v-else>
      <p v-if="row" class="account-flow-name">
        {{ row.realname }} · {{ row.username }}
        <span v-if="row.personKey"> · {{ row.personKey }}</span>
      </p>
      <p v-else>{{ $t('hcm.account.passwordHint') }}</p>

      <!-- 关联和换绑先查人员目录，候选再进入下面的表单。 -->
      <div v-if="linking" class="account-flow-people">
        <p>{{ $t('hcm.account.bindingHint') }}</p>
        <AInputSearch
          v-model:value="term"
          allow-clear
          :aria-label="$t('hcm.account.picker')"
          :disabled="pending"
          :loading="loading"
          :placeholder="$t('hcm.account.picker')"
          @search="candidates(1)"
        />
        <APagination
          v-if="total > 20"
          size="small"
          :current="page"
          :page-size="20"
          :show-size-changer="false"
          :total="total"
          :disabled="pending"
          @change="candidates"
        />
        <p v-if="!loading && !failure && options.length === 0" role="status">
          {{ $t('hcm.account.unverified') }}
        </p>
      </div>
      <AccountEditor
        :action="action"
        :initial="draft"
        :people="options"
        :pending="pending || loading"
        @preview="showImpact"
        @cancel="emit('cancel')"
      />
    </template>
  </section>
</template>

<style scoped>
.account-flow,
.account-flow-people {
  display: grid;
  gap: var(--os-s4);
  min-width: 0;
  font-size: var(--os-t-md);
  line-height: var(--os-lh);
}

.account-flow p {
  margin: 0;
  color: var(--os-ink-2);
}

.account-flow p.account-flow-name {
  font-weight: var(--os-w-bold);
  color: var(--os-ink);
  overflow-wrap: anywhere;
}

/* 人员查询和下面的正式表单分开。 */
.account-flow-people {
  gap: var(--os-s2);
  padding: var(--os-s3) var(--os-s4);
  background: var(--os-sunken);
  border-radius: var(--os-r-md);
}
</style>
