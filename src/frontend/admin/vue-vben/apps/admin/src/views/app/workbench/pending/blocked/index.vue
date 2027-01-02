<script setup lang="ts">
// 处置详情不打开普通审批的证件、银行卡和材料。
import type { Ticket } from '../../../personnel/approval/desk';
import type { Detail, Page } from './workflow';

import { computed, onMounted, ref, shallowRef } from 'vue';
import { useRouter } from 'vue-router';

import { personnelFailure, personnelMessage, usePersonnel } from '#/api';
import { OsList, OsNotice, OsRow, OsStatus } from '#/components/os';
import { say } from '#/views/app/workflow/tickets/text';

import Fields from '../../../personnel/approval/fields.vue';
import {
  PersonnelHistory,
  PersonnelState,
  PersonnelSteps,
} from '../../../personnel/shared';
import {
  allowed,
  disposition,
  documentType,
  instructions,
  stepsFor,
} from './actions';
import DecisionBar from './decision-bar.vue';
import { blockedText as b } from './labels';
import { historyRow } from './list';
import { reviewHint, reviewKind } from './reviews';
import { candidates, loadDetail } from './workflow';

const props = defineProps<{
  row: Ticket; // 工作台单据
  zone: string; // 公司时区
}>();
const emit = defineEmits<{
  close: []; // 不刷新列表
  conflict: []; // 版本已变
  done: []; // 重新取单
  locked: [value: boolean]; // 正在办理
}>();
const { approval } = usePersonnel();
const router = useRouter(); // 仅跳已有经办入口
const detail = shallowRef<Detail>(); // 当前处置详情
const page = shallowRef<Page>(); // 换人名单
const error = ref(''); // 已翻译的加载错误
const busy = ref(false); // 拉取详情及翻页期间禁止处置
const locked = ref(false); // 确认期间不切换候选
// 独立核对的动作由本页最新候选查询给出。
const review = computed(
  () =>
    reviewKind(props.row) && props.row.actions?.includes('REVIEW_CANDIDATES'),
);
const ticket = computed(() => {
  const row = detail.value?.ticket ?? props.row;
  return review.value ? { ...row, actions: page.value?.actions ?? [] } : row;
});
const situation = computed(() => disposition(ticket.value));
const options = computed(() => allowed(ticket.value, page.value?.pool));
const entry = computed(() => documentType(ticket.value) === 'ENTRY');
// 只有没有处置按钮时才补充动态分派或暂停的提示。
const hint = computed(() => {
  if (review.value && page.value && options.value.length === 0)
    return reviewHint(ticket.value, page.value.pool);
  return undefined;
});
const approvalStep = computed(() => situation.value === 'approval');
const self = computed(() => ticket.value.mine && options.value.length === 0);
// 仅根据办理记录确认已到岗，不从审批通过推断入职完成。
const flow = computed(() =>
  stepsFor(
    ticket.value,
    detail.value?.records.some((item) => item.action === 'ARRIVED') ?? false,
  ),
);
const steps = computed(() =>
  flow.value.keys.map((key) =>
    key === 'processing' && ticket.value.blockedStep
      ? ticket.value.blockedStep
      : b(key),
  ),
);
const history = computed(
  () =>
    detail.value?.records.map((record) => historyRow(record, props.zone, b)) ??
    [],
);

// 只在本步需要查新候选时请求名单，不给用户选一个人。
async function readCandidates(next: number) {
  const row = ticket.value;
  if (
    !review.value &&
    !row.actions?.some((a) => a === 'REASSIGN' || a === 'EXCEPTION_RETURN')
  )
    return;
  const snapshot = next === 1 ? undefined : page.value?.snapshot;
  page.value = await candidates(approval, row, next, snapshot);
}

// 任何重读先收回按钮。名单已变时回到工作台重新查询。
async function load(next = 1) {
  if (busy.value || locked.value) return;
  busy.value = true;
  error.value = '';
  try {
    if (!detail.value) detail.value = await loadDetail(approval, props.row);
    await readCandidates(next);
  } catch (error_) {
    if (personnelFailure(error_) === 409) emit('conflict');
    error.value = personnelMessage(error_);
    detail.value = undefined;
    page.value = undefined;
  } finally {
    busy.value = false;
  }
}

// 提交中的单据不允许关闭抽屉。
function lock(value: boolean) {
  locked.value = value;
  emit('locked', value);
}

// 对原离职或本人发起的事项，回原入口核实处理资格。
function go(name: string) {
  emit('close');
  void router.push({ name });
}
onMounted(() => load());
</script>

<template>
  <PersonnelState
    :state="error ? 'failed' : detail ? 'ready' : 'loading'"
    :message="error"
    @retry="load()"
  >
    <template v-if="detail">
      <PersonnelSteps :current="flow.current" :steps="steps" />
      <!-- 核查中的单据不能复办，原因直接使用本单的获权文字。 -->
      <OsNotice :kind="situation === 'checking' ? 'warn' : 'bad'">
        <strong>{{ b(`state.${situation}`) }}</strong>
        <p v-if="ticket.blockedReason">{{ ticket.blockedReason }}</p>
        <p v-if="ticket.nextStep">{{ ticket.nextStep }}</p>
        <p v-if="options.includes('REASSIGN')">
          {{ b('all', { count: page?.total ?? 0 }) }}
        </p>
      </OsNotice>
      <section v-if="Object.values(detail.fields).some(Boolean)">
        <h3 v-if="entry" class="blocked-title">{{ b('entryInfo') }}</h3>
        <Fields :values="detail.fields" />
      </section>
      <!-- 只展示当前处置授权下的合格人，前后页共用名单快照。 -->
      <section v-if="page && page.people.length > 0">
        <h3 class="blocked-title">
          {{ b(review ? 'reviewers' : 'action.REASSIGN') }}
        </h3>
        <OsList
          :aria-busy="busy"
          :label="b(review ? 'reviewers' : 'action.REASSIGN')"
        >
          <OsRow v-for="(person, i) in page.people" :key="i">
            {{ person.name }}
            <!-- 没有返回负责范围时不写空的一行。 -->
            <template v-if="person.scopes?.length" #meta>
              <span>{{ b('scope') }}</span>
              <span>{{ person.scopes.join(b('separator')) }}</span>
            </template>
            <template #action>
              <OsStatus kind="good">
                {{ say(review ? 'blocked.canCheck' : 'blocked.canApprove') }}
              </OsStatus>
            </template>
          </OsRow>
        </OsList>
        <a-pagination
          v-if="page.total > 20"
          class="mt-3 text-right"
          :current="page.page"
          :page-size="20"
          :disabled="locked || busy"
          :total="page.total"
          :show-size-changer="false"
          @change="load"
        />
      </section>
      <OsNotice v-if="hint">{{ b(hint) }}</OsNotice>
      <OsNotice v-if="self">
        <strong>{{ b('self') }}</strong>
        <p>{{ b('selfHint') }}</p>
        <template #action>
          <a-button
            v-if="router.hasRoute('PersonnelMine')"
            @click="go('PersonnelMine')"
          >
            {{ b('mine') }}
          </a-button>
        </template>
      </OsNotice>
      <!-- 每种受阻原因给出独立的处理指引，避免把未生效当作可以任意终止。 -->
      <section v-else-if="!approvalStep || !options.includes('REASSIGN')">
        <h3 class="blocked-title">{{ b('how') }}</h3>
        <p class="blocked-guide">
          {{ b(`guide.${instructions(ticket)}`) }}
          <a-button
            v-if="
              instructions(ticket) === 'exitOptions' &&
              router.hasRoute('PersonnelExit')
            "
            :disabled="locked"
            type="link"
            @click="go('PersonnelExit')"
          >
            {{ b('exit') }}
          </a-button>
        </p>
      </section>
      <DecisionBar
        :ticket="ticket"
        :pool="page?.pool"
        :disabled="busy"
        :names="page?.people.map((p) => p.name).join(b('separator'))"
        @locked="lock"
        @done="emit('done')"
        @close="emit('close')"
        @conflict="emit('conflict')"
      >
        <PersonnelHistory
          :rows="history"
          :title="approvalStep ? b('approvalHistory') : undefined"
        />
      </DecisionBar>
    </template>
  </PersonnelState>
</template>
<style scoped>
.blocked-title {
  margin: 0 0 var(--os-s2);
  font-size: 16px;
  font-weight: var(--os-w-bold);
}

.blocked-guide {
  margin: 0;
  line-height: var(--os-lh);
}

/* 提醒条里的说明接着标题往下写。 */
:deep(.os-notice p) {
  margin: 2px 0 0;
}
</style>
