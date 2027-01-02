<script setup lang="ts">
// 图44提交、生效和图41的原单动作。更改当前单据前再次核查。
import type { Row } from './list';

import type { PersonnelGroups } from '#/api';

import { computed, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import { Modal as AModal, notification } from 'ant-design-vue';

import {
  personnelFailure,
  personnelLabel,
  personnelMessage,
  usePersonnel,
} from '#/api';
import { OsFacts, OsNotice } from '#/components/os';
import { say } from '#/views/app/workflow/tickets/text';

import { dailySession } from '../personnel/roster-daily';
import {
  PersonnelReason,
  PersonnelState,
  PersonnelTag,
} from '../personnel/shared';
import { takeover } from '../personnel-entry/takeover';
import Checks from './checks.vue';
import {
  actionBody,
  approvalResult,
  commit,
  prepare,
  revisionResult,
  voidBody,
} from './commands';
import { actionsFor } from './list';
import { t } from './presentation';
import { freshRow, readRevision } from './revision';
import { confirmation, operation, submission, verification } from './session';

const props = defineProps<{ action: string; row: Row }>(); // 选中行和获准动作
const emit = defineEmits<{
  close: [];
  done: [];
  refresh: [];
  verify: [name: string];
}>();
const api = usePersonnel(clear);
const session = dailySession();
const data = shallowRef<Awaited<ReturnType<typeof readRevision>>>();
const member = ref<number>(); // 接手人
const members = takeover(props.row, api.approval.ListReassignmentCandidates);
const reason = ref<InstanceType<typeof PersonnelReason>>();
const busy = ref(false);
const loaded = ref(false);
const error = ref('');
const latest = shallowRef<Row>(); // 409或待查时只展示最新资料
const needsReason = ['CONFIRM_CANCEL', 'REQUEST_CANCEL', 'TAKE_OVER'].includes(
  props.action,
);
const action = props.action;
type Body = Parameters<
  PersonnelGroups['approval']['ChangePersonnelApproval']
>[0];
const change = operation(
  (body: Body) => commit(body, api.approval.ChangePersonnelApproval),
  lookup,
  (body) => approvalResult(body, api.approval.PreviewPersonnelApproval),
);
// 删除后不再有可供查看的原稿，使用原请求查询作废回执。
const remove = operation(api.move.VoidPersonnelPageRevision, lookup, (input) =>
  revisionResult(
    input,
    input.requestId,
    'VOID',
    api.approval.ReadPersonnelPageCompare,
  ),
);
const task = action === 'DELETE' ? remove : change;
const unknown = computed(() => task.unknown.value);
const stale = ref(false);
const blocked = computed(
  () => task.conflict.value || stale.value || unknown.value,
);
const detail = computed(() => data.value?.reply.comparison);
const verifyAction = computed(() => verification(props.row, detail.value));
// 与列表共用业务名称，晋升不能退回调动名称。
const typeName = computed(() => {
  const type = detail.value?.moveType ?? props.row.moveType;
  return type ? personnelLabel('move', type) : '';
});
// 确认生效时明确员工和异动类别。
const title = computed(() => {
  if (action === 'SUBMIT') return t('confirm');
  if (action !== 'APPLY') return t(action);
  return t('confirmEffect', {
    employee: props.row.employeeName ?? '',
    kind: typeName.value,
  });
});
const hint = computed(() => t(`${action}_hint`));
// 办的是谁的哪一件，没有返回的项目不占一行。
const facts = computed(() => {
  const { content, effectiveOn, employeeName, situation, staffNo } = props.row;
  const moveType = detail.value?.moveType ? undefined : typeName.value;
  const values = {
    employeeName: [employeeName, staffNo].filter(Boolean).join(' · '),
    moveType,
    content,
    effectiveOn,
    situation,
  };
  return Object.entries(values)
    .filter(([, value]) => value)
    .map(([key, value]) => ({ key, label: t(key), value }));
});
// 被别人改过、结果没查清、普通失败，三种说法分开。
const warning = computed(() => {
  if (unknown.value) return t('pendingResult');
  return blocked.value ? say('change.moved') : error.value;
});

// 对照缺失或编制冲突时保留查看与返回，不提供送审。
const allowed = computed(() => {
  if (
    blocked.value ||
    !actionsFor(props.row).includes(action) ||
    action === 'VIEW'
  )
    return false;
  if (action === 'APPLY' || action === 'CONFIRM_CANCEL')
    return confirmation(props.row, action, detail.value);
  if (action === 'SUBMIT') return submission(props.row, detail.value);
  if (action === 'TAKE_OVER') return members.selectable(member.value);
  return true;
});

// 失权后关闭原因弹窗、清空原稿。
function clear() {
  session.clear();
  data.value = undefined;
  latest.value = undefined;
  members.data.items = [];
  reason.value?.close();
}

// 冲突或结果不明只回读，不将待办消失等同于成功。
async function lookup() {
  const row = await freshRow(
    props.row.caseId ?? '',
    api.move.ListPersonnelMoves,
  );
  latest.value = row;
  emit('refresh');
}

// 读取时区分经办对照和接手候选，失效版本不允许旧按钮继续。
async function load() {
  const valid = session.start();
  error.value = '';
  try {
    if (action === 'TAKE_OVER') await members.next();
    if (['APPLY', 'CONFIRM_CANCEL', 'SUBMIT', 'VIEW'].includes(action)) {
      const reply = await readRevision(
        props.row,
        api.approval.ReadPersonnelPageCompare,
        action === 'SUBMIT' ||
          (action === 'VIEW' && !props.row.executionVersion)
          ? api.move.ReadPersonnelMovePay
          : undefined,
      );
      if (valid()) data.value = reply;
    }
    if (valid()) loaded.value = true;
  } catch (error_) {
    if (valid()) failed(error_);
  }
}

// 409 后必须看最新内容，不能覆盖原版本。
function failed(error_: unknown) {
  if (personnelFailure(error_) === 409) stale.value = true;
  error.value = personnelMessage(error_);
  if (blocked.value) reason.value?.close();
}

// 按原单执行删除或先预览再签署审批命令。
async function write(text?: string) {
  const row = props.row;
  if (action === 'DELETE') return remove.run(voidBody(row));
  const body = actionBody({ row, action, member: member.value, reason: text });
  const signed = await prepare(body, api.approval.PreviewPersonnelApproval);
  return change.run(signed);
}

// 回执只表示动作受理，确认取消与确认生效均须回读实际结果。
async function confirm(text?: string) {
  if (busy.value || !allowed.value) return;
  const valid = session.start();
  busy.value = true;
  try {
    const receipt = await write(text);
    if (!valid() || !receipt) return;
    finish();
  } catch (error_) {
    if (valid()) failed(error_);
    if (needsReason) throw error_;
  } finally {
    busy.value = false;
  }
}

// 直接受理与查到原回执都刷新名单，取消首签仍需他人确认。
function finish() {
  notification.success({
    message: t(action === 'REQUEST_CANCEL' ? 'other' : 'done'),
  });
  emit('done');
}

// 仅版本冲突或接手查看最新进度，接手不属于审批结果查询范围。
async function check() {
  if (busy.value) return;
  const valid = session.start();
  busy.value = true;
  try {
    if (!unknown.value || action === 'TAKE_OVER') return await lookup();
    const receipt = await task.query();
    if (valid() && receipt) finish();
  } catch (error_) {
    if (valid()) failed(error_);
  } finally {
    busy.value = false;
  }
}
onMounted(load);
onBeforeUnmount(clear);
</script>
<template>
  <AModal
    open
    :title="title"
    :width="action === 'SUBMIT' || action === 'VIEW' ? 760 : 540"
    :closable="!busy"
    :mask-closable="false"
    @cancel="!busy && emit('close')"
  >
    <div class="flex flex-col gap-3">
      <OsFacts v-if="facts.length > 0" :rows="facts" />
      <PersonnelState
        v-if="!blocked"
        :state="loaded ? 'ready' : error ? 'failed' : 'loading'"
        :message="error"
        @retry="load"
      >
        <Checks
          v-if="detail"
          :day="row.effectiveOn"
          :detail="detail"
          :pay="data?.pay"
        />
        <template v-if="action === 'SUBMIT'">
          <OsNotice v-if="!allowed" kind="bad">
            {{ t('submissionBlocked') }}
          </OsNotice>
          <p v-else>
            {{
              t(
                row.otherStoreName && row.otherStoreName !== row.storeName
                  ? 'receiveStep'
                  : 'approvalStep',
              )
            }}
          </p>
        </template>
        <!-- 接手人仅从原单返回的候选中选择。 -->
        <template v-if="action === 'TAKE_OVER'">
          <a-select
            v-model:value="member"
            class="w-full"
            :options="members.data.items"
            :placeholder="t('takeover')"
          />
          <p v-if="members.data.items.some((x) => x.disabled)" role="alert">
            {{ $t('personnelEntry.sameCandidate') }}
          </p>
          <a-button v-if="members.data.more" type="link" @click="load">
            {{ t('more') }}
          </a-button>
        </template>
        <p v-if="action !== 'VIEW'">
          {{ hint }}
        </p>
      </PersonnelState>
      <OsNotice v-if="blocked || (error && loaded)" kind="bad">
        {{ warning }}
      </OsNotice>
      <div v-if="latest">
        <strong>
          {{ t('latest') }}
        </strong>
        <PersonnelTag :value="latest.progress" />
        <p>
          {{
            [latest.content, latest.effectiveOn, latest.situation]
              .filter(Boolean)
              .join(' · ')
          }}
        </p>
      </div>
    </div>
    <template #footer>
      <a-button :disabled="busy" @click="emit('close')">
        {{ t(action === 'VIEW' ? 'close' : 'cancel') }}
      </a-button>
      <!-- 日期锁定时仅引导到已授权的核查入口。 -->
      <a-button
        v-if="!blocked && verifyAction"
        type="primary"
        @click="emit('verify', verifyAction)"
      >
        {{ t(verifyAction) }}
      </a-button>
      <a-button v-if="blocked" type="primary" :loading="busy" @click="check">
        {{ t(unknown ? 'QUERY' : 'look') }}
      </a-button>
      <a-button
        v-else-if="loaded && allowed"
        type="primary"
        :danger="action === 'DELETE'"
        :loading="busy"
        @click="needsReason ? reason?.open() : confirm()"
      >
        {{ t(action === 'SUBMIT' ? 'proceed' : action) }}
      </a-button>
    </template>
  </AModal>
  <PersonnelReason
    v-if="needsReason"
    ref="reason"
    :title="title"
    :consequence="hint"
    :save="confirm"
  />
</template>
