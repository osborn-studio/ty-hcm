<script setup lang="ts">
// 图 38、39 的办理窗口。先建草稿核对两档，最终确认才送审。
import type { Mode, RecordLine } from './pair';
import type { Choice, Context, Receipt } from './review';

import { computed, onMounted, ref, shallowRef } from 'vue';

import { useVbenDrawer, useVbenModal } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { Radio as ARadio, notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { personnelFailure, usePersonnel } from '#/api';
import { OsNotice, useSeen } from '#/components/os';

import { PersonnelTag } from '../shared';
import Comparison from './comparison.vue';
import {
  companyName,
  drafts,
  precheck,
  splitTarget,
  text as t,
} from './display';
import Ownership from './ownership.vue';
import {
  blocker,
  cardResults,
  decide,
  needsProof,
  openInput,
  originalRows,
  ownerProblem,
  pairIssue,
  proof,
} from './pair';
import { inspect, review } from './review';
import Search from './search.vue';
import Verify from './verify.vue';

import '../roster-look.css';

const props = defineProps<{ row: RecordLine; split: boolean }>();
const emit = defineEmits<{ close: []; refresh: [] }>();
const { roster, approval } = usePersonnel();
const other = shallowRef<RecordLine | undefined>(
  props.split ? splitTarget(props.row) : undefined,
); // 对方定位
const mode = ref<Mode | undefined>(props.split ? 'split' : undefined); // 保留方向
const receipt = shallowRef<Receipt>(); // 原申请
const context = shallowRef<Context>(); // 当前原件和清单
const pending = computed(() => drafts(props.row, props.split)); // 可续办的待补证原单
const reason = ref(''); // 草稿原因
const busy = ref(false); // 点击锁
const waiting = ref(false); // 暂待补证
const unknown = ref(false); // 结果待查
let submissionId = ''; // 只在本次窗口内用于送审回查
const error = ref(''); // 错误提示
const failureNote = useSeen(error); // 失败说明，出现时滚到眼前
const submitted = ref(''); // 送审进度
const choices = ref<Record<string, string>>({}); // 各记录原归属
const choice = ref(fresh()); // 核实状态
const requests = new Map<string, string>(); // 只在本次办理内识别同一动作
const title = computed(() =>
  props.split
    ? $t('personnelMerge.splitTitle', { name: props.row.fields?.name ?? '' })
    : t('merge'),
);
// 两份原档各自的工号。
const from = computed(
  () => context.value?.pair.fromArchive?.jobs?.[0]?.staffNumber,
);
const to = computed(
  () => context.value?.pair.toArchive?.jobs?.[0]?.staffNumber,
);
const rows = computed(() => originalRows(context.value?.pair ?? {}));
const cards = computed(() => cardResults(context.value?.pair ?? {})); // 换过卡时两边各用哪张
const changed = ref(false); // 送审后仍提示核对工资卡
const blocked = computed(() => {
  if (context.value) return blocker(context.value.pair);
  return props.split ? undefined : precheck(props.row, other.value);
});
const ready = computed(() => {
  const item = context.value;
  const { from, to, selected, temporaryNumber } = choice.value;
  if (!item || busy.value || blocked.value || unknown.value) return false;
  if (props.split && ownerProblem(rows.value, choices.value)) return false;
  if (needsProof(item.pair) && !temporaryNumber.trim()) return false;
  return decide(item.pair, from, to, selected);
});

// 修改原因在开单时固定，保留草稿时不另发提交。
const [Form, form] = useVbenForm({
  layout: 'vertical', // 名称写在输入框上面，手机上不挤
  showDefaultActions: false,
  wrapperClass: 'grid-cols-1',
  schema: [
    {
      component: 'Textarea',
      fieldName: 'reason',
      rules: 'required',
      label: props.split ? $t('personnel.reason') : t('reason'),
      componentProps: { maxlength: 500, rows: 2 },
    },
  ],
});
const options = {
  openAutoFocus: true, // 打开后键盘从窗口里开始走
  onBeforeClose: () => !busy.value,
  onOpenChange(open: boolean) {
    if (open) return;
    clear();
    if (submitted.value || receipt.value || unknown.value) emit('refresh');
    else emit('close');
  },
};
const [Drawer, drawer] = useVbenDrawer(options);
const [Split, splitModal] = useVbenModal(options);
const panel = props.split ? splitModal : drawer; // 撤销使用宽弹窗
const [Confirm, confirm] = useVbenModal({
  onConfirm: () => {
    confirm.close();
    void run(send);
  },
});

// 分侧重新核实，旧凭据和临时原号不复用。
function fresh(): Choice {
  return {
    from: proof(),
    to: proof(),
    selected: '',
    documentKind: 'CN_ID',
    temporaryNumber: '',
  };
}

// 草稿已留在后台，只释放本次核对。
function clear() {
  context.value = undefined;
  choice.value = fresh();
  choices.value = {};
}

// 后台确认过的同一申请只使用一个请求号。
function ticket(data: object) {
  const key = JSON.stringify(data);
  const id = requests.get(key) ?? crypto.randomUUID();
  requests.set(key, id);
  return id;
}

// 取消或重新选择时必须再选保留方向。
function select(row?: RecordLine) {
  mode.value = undefined;
  other.value = row;
}

// 直接核对原稿，不能再发一次开单。
function resume(draft: ReturnType<typeof drafts>[number]) {
  receipt.value = draft.receipt;
  other.value = draft.other;
  mode.value = draft.mode;
  return run(reload);
}

// 使用原合并修订或选中档案，不从工号推算方向。
async function open() {
  const validation = await form.validate();
  if (blocked.value || !validation.valid) return;
  const values = await form.getValues();
  reason.value = String(values.reason ?? '').trim();
  const data =
    mode.value &&
    other.value &&
    openInput(props.row, other.value, mode.value, reason.value);
  if (!data) {
    error.value = props.row.personNo && !props.split ? 'invalid' : 'reselect';
    return;
  }
  receipt.value = await roster.OpenPersonnelRecordPair({
    ...data,
    requestId: ticket(data),
  });
  await reload();
}

// 草稿原封不动，重新核实前释放所有选择。
async function reload() {
  clear();
  waiting.value = false;
  if (!receipt.value) return;
  context.value = await inspect(roster, receipt.value);
}

// 缺少证明只保留原申请。
function waitForProof() {
  clear();
  waiting.value = true;
}

// 请求号只与非原文的核实结论关联。
async function send() {
  const item = context.value;
  if (!item) return;
  const { selected, from, to, documentKind } = choice.value;
  submissionId = ticket({
    basis: item.pair.basis,
    selected,
    from,
    to,
    documentKind,
  });
  const reply = await review(
    roster.ReviewPersonnelRecordPair,
    item,
    choice.value,
    submissionId,
  );
  changed.value = cards.value.length > 0;
  submitted.value = reply.state || 'PENDING';
  clear();
}

// 仅按本人送审的原单、原动作和原请求号读取结果，不再发送核验材料。
async function check() {
  const caseId = receipt.value?.caseId;
  if (!caseId || !submissionId) return;
  const result = await approval.PreviewPersonnelApproval({
    action: 'SUBMIT',
    caseId,
    requestId: submissionId,
    resultOnly: true,
  });
  if (result.caseId !== caseId || result.resultAction !== 'SUBMIT') return;
  if (!result.state) return;
  submitted.value = result.state;
  unknown.value = false;
  clear();
}

// 预览与提交的网络中断分别处理。
function isPreview(cause: unknown) {
  return (
    cause && typeof cause === 'object' && Reflect.get(cause, 'preview') === true
  );
}

// 已知冲突废弃旧依据，结果不明只可回查。
async function run(action: () => Promise<void>) {
  if (busy.value || (unknown.value && action !== check)) return;
  error.value = '';
  busy.value = true;
  try {
    await action();
  } catch (error_) {
    const code = personnelFailure(error_);
    unknown.value ||=
      !isPreview(error_) &&
      (action === send || (action === open && !receipt.value)) &&
      (code === 'network' || code === 503);
    if (unknown.value || (code === 409 && receipt.value)) clear();
    error.value = pairIssue(code, error_, !!receipt.value);
    if (error.value === 'transfer')
      notification.error({ message: $t('personnelProfile.transfer') });
  } finally {
    busy.value = false;
  }
}

onMounted(() => panel.open());
</script>
<template>
  <component
    :is="split ? Split : Drawer"
    :class="split ? 'w-[1092px] max-w-full' : 'w-[720px] max-w-full'"
    :title="title"
  >
    <div class="roster-look merge-body" :inert="busy">
      <!-- 结果、等待和出错都用提醒条，图形加文字。 -->
      <OsNotice v-if="submitted" kind="good" role="status">
        <PersonnelTag :value="submitted" /> {{ t('submitted') }}
        <!-- 换过工资卡的，送审后仍提醒核对。 -->
        <p v-if="changed">{{ t('cardCheck') }}</p>
      </OsNotice>
      <OsNotice v-else-if="unknown" kind="warn" role="status">
        {{ t(receipt ? 'unknown' : 'draftUnknown') }}
      </OsNotice>
      <OsNotice v-else-if="waiting">{{ t('waitHint') }}</OsNotice>
      <template v-else>
        <!-- 只有在原方向尚未冻结前允许换档。 -->
        <a-button
          v-for="(draft, index) in !receipt ? pending : []"
          :key="draft.receipt.caseId"
          type="link"
          @click="resume(draft)"
        >
          {{ t('wait') }} {{ index + 1 }} · {{ t('continue') }}
        </a-button>
        <Search v-if="!split && !receipt" :here="row" @select="select" />
        <template v-if="other && !split">
          <Comparison :here="row" :other="other" :context="context" />
          <div class="merge-choice">
            <strong>{{ t('keep') }}</strong>
            <ARadio
              v-for="side in ['keepHere', 'keepOther'] as const"
              :key="side"
              :checked="mode === side"
              :disabled="!!receipt"
              @change="mode = side"
            >
              {{ t('staffNo') }}
              {{
                side === 'keepHere'
                  ? row.fields?.staffNo
                  : other.fields?.staffNo || (mode === 'keepHere' ? from : to)
              }}
            </ARadio>
          </div>
        </template>
        <Ownership
          v-if="split && context"
          v-model="choices"
          :rows="rows"
          :pair="context.pair"
        />
        <Form v-if="!receipt" />
        <p v-else-if="reason" class="break-words">
          <strong>{{ split ? $t('personnel.reason') : t('reason') }}</strong>
          {{ reason }}
        </p>
        <OsNotice v-if="blocked" kind="bad">{{ t(blocked) }}</OsNotice>
        <template v-else-if="context">
          <Verify v-model="choice" :context="context" />
          <template v-if="!split">
            <h3>{{ t('after') }}</h3>
            <table class="roster-grid merge-effects">
              <thead>
                <tr>
                  <th scope="col">{{ t('content') }}</th>
                  <th scope="col">{{ t('effect') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="item in context.pair.companies" :key="item.company">
                  <td>
                    {{ companyName(item.company, row, other) }}
                    {{ t('staffNo') }}
                  </td>
                  <td>
                    {{
                      $t('personnelMerge.numberHint', {
                        staff: item.staffNumber,
                      })
                    }}
                  </td>
                </tr>
                <tr>
                  <td>{{ t('positions') }}</td>
                  <td>{{ t('positionHint') }}</td>
                </tr>
                <tr v-if="context.pair.fromArchive?.endingBindings?.length">
                  <td>{{ t('account') }}</td>
                  <td>{{ $t('personnelMerge.accountHint', { from, to }) }}</td>
                </tr>
                <tr>
                  <td>{{ t('attendance') }}</td>
                  <td>{{ t('attendanceHint') }}</td>
                </tr>
              </tbody>
            </table>
            <p>{{ t('numbersHint') }}</p>
          </template>
          <!-- 换过卡再拆开时先说明两边各用哪张，不显示卡号。 -->
          <template v-if="cards.length > 0">
            <h3 class="text-base font-semibold">{{ t('cardTitle') }}</h3>
            <p v-for="item in cards" :key="item.staff">
              {{ t('staffNo') }} {{ item.staff }} {{ t(`card${item.card}`) }}
            </p>
            <p>{{ t('cardCheck') }}</p>
          </template>
          <p v-else>{{ t('cardHint') }}</p>
        </template>
        <OsNotice v-if="error" ref="failureNote" kind="bad">
          {{
            error === 'transfer' ? $t('personnelProfile.transfer') : t(error)
          }}
          <span
            v-if="split && ['blocked', 'expired'].includes(error)"
            class="block"
          >
            {{ t('splitCheck') }}
          </span>
          <span v-if="!split && error === 'blocked'" class="block">
            {{ t('numbersHint') }}
          </span>
        </OsNotice>
      </template>
    </div>
    <template #footer>
      <a-button :disabled="busy" @click="panel.close()">
        {{
          $t(
            submitted || waiting || unknown
              ? 'personnelDetail.close'
              : 'personnel.cancel',
          )
        }}
      </a-button>
      <a-button
        v-if="unknown && receipt"
        type="primary"
        :loading="busy"
        @click="run(check)"
      >
        {{ $t('personnelProfile.check') }}
      </a-button>
      <template v-else-if="!submitted && !unknown">
        <a-button
          v-if="!receipt"
          type="primary"
          :loading="busy"
          :disabled="!!blocked"
          @click="run(open)"
        >
          {{ t('open') }}
        </a-button>
        <a-button
          v-else-if="!context"
          type="primary"
          :loading="busy"
          @click="run(reload)"
        >
          {{ t('continue') }}
        </a-button>
        <template v-else-if="!blocked">
          <a-button :disabled="busy" @click="waitForProof">
            {{ t('wait') }}
          </a-button>
          <a-button
            type="primary"
            :loading="busy"
            :disabled="!ready"
            @click="split ? run(send) : confirm.open()"
          >
            {{ $t('personnelProfile.submit') }}
          </a-button>
        </template>
      </template>
    </template>
    <!-- 保留方向、账号和历史在送审前再确认一次。 -->
    <Confirm
      v-if="!split"
      :title="t('confirm')"
      :confirm-text="t('send')"
      :cancel-text="$t('personnel.cancel')"
    >
      <p>{{ $t('personnelMerge.confirmDetail', { from, to }) }}</p>
      <p v-if="context?.pair.fromArchive?.endingBindings?.length">
        {{ $t('personnelMerge.accountHint', { from, to }) }}
      </p>
      <p>{{ t('approval') }}</p>
    </Confirm>
  </component>
</template>
<style scoped>
/* 查找、对照、核实和结果上下排，间距一致。 */
.merge-body {
  display: grid;
  gap: var(--os-s4);
  justify-items: start;
  padding: var(--os-s3);
  line-height: var(--os-lh);

  @media (width <= 760px) {
    padding: 0;
  }
}

.merge-body > :not(.ant-btn) {
  width: 100%;
  min-width: 0;
}

/* 影响表首列与图 38 一致。 */
.merge-effects td:first-child {
  width: 130px;
}

/* 保留哪份在手机上可以换行，每项够手指点。 */
.merge-choice {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s1) var(--os-s3);
  align-items: center;
}

.merge-choice :deep(.ant-radio-wrapper) {
  align-items: center;
  min-height: var(--os-ctl-s);
}
</style>
