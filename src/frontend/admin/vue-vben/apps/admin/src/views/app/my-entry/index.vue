<script setup lang="ts">
// 本人入口只使用本人列表，所有业务操作均重新绑定当前单据。
import {
  computed,
  nextTick,
  onActivated,
  onDeactivated,
  onMounted,
  onScopeDispose,
  ref,
  watch,
} from 'vue';
import { onBeforeRouteLeave, useRoute } from 'vue-router';

import { Page } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { Modal as AModal } from 'ant-design-vue';

// 页面骨架、卡片、状态和提示都用公共组件。
import { onPersonnelClear, personnelLabel } from '#/api';
import {
  OsCard,
  OsFacts,
  OsNotice,
  OsPage,
  OsState,
  OsStatus,
  OsSteps,
  OsTimeline,
  showToast,
} from '#/components/os';
import { useBackLayer } from '#/layouts/back';
import { isFeishuPhone } from '#/stores/feishu/phone';

// 每一块内容各自一个组件，这里只安排先后和切换。
import { useAutosave } from './autosave';
import { displayTime, entryProgress, offerRows, stepFor } from './display';
import EntryAnswer from './entry-answer.vue';
import EntryBar from './entry-bar.vue';
import EntryConflict from './entry-conflict.vue';
import EntryConsent from './entry-consent.vue';
import EntryCorrections from './entry-corrections.vue';
import EntryDrop from './entry-drop.vue';
import EntryFixed from './entry-fixed.vue';
import EntryFollowup from './entry-followup.vue';
import EntryHome from './entry-home.vue';
import EntryMissing from './entry-missing.vue';
import EntryOffer from './entry-offer.vue';
import EntryReview from './entry-review.vue';
import EntryTrouble from './entry-trouble.vue';
// 清点、标题、离开确认和逐项说明。
import { entryItems, entryTally, entryTitle } from './home';
import { leaveDecision } from './leave';
import { entryMistakes } from './mistakes';
import {
  entryFields,
  entryLabel,
  entryMaterials,
  EntryMaterials,
  EntryProfile,
  EntryRecognition,
  entryValue,
  missingEntry,
} from './shared';
import { text } from './words';
import { useMyEntry } from './workflow';

const route = useRoute();
const flow = useMyEntry();
const {
  view,
  data,
  sources,
  answerInfo,
  truth,
  checked,
  both,
  ids,
  page,
  total,
  can,
  busy,
  dirty,
  conflict,
  blocked,
  failure,
  invalid,
  inaccessible,
  pending,
  unsent,
  confirmKeys,
  ready,
} = flow;
const step = ref(0); // 零是本人首页
const dateOpen = ref(false); // 日期变化
const answerOpen = ref(false); // 代录核对
const submitOpen = ref(false); // 最后一次确认
const visited = ref(false); // 显示缺项
const opened = ref(false); // 第一次读取结束前不说没有单据
const leave = leaveDecision(dirty, save);
const root = ref<HTMLElement>(); // 定位当前单据内的缺项
const supplement = computed(() => can('SUPPLEMENT'));
const canSubmit = computed(() => can('SUBMIT') || supplement.value);
// 上传和确认页面就地显示后台提示，离开表单时停止查询。
flow.followHints(
  computed(() => canSubmit.value && (step.value >= 2 || supplement.value)),
);
const writable = computed(() => can('SAVE') || canSubmit.value);
const canAnswer = computed(() => can('CONFIRM') || can('DISPUTE'));
const missing = computed(() => missingEntry(data.value));
const errors = computed(() => (visited.value ? missing.value : []));
// 保存没通过时才逐项说明，改对一项就撤下一项。
const mistakes = computed(() =>
  invalid.value && writable.value
    ? entryMistakes(data.value, view.value?.values)
    : {},
);
const located = ref(false); // 这次没通过是否找得出是哪一项
const notice = computed(() => {
  if (!invalid.value || !writable.value) return failure.value;
  const count = Object.keys(mistakes.value).length;
  if (count > 0) return text('wrongItems', { count });
  return located.value ? '' : text('wrongUnknown');
});
const tally = computed(() => entryTally(entryItems(data.value)));
// 先拍照会拍错证件，类型存好后才放开证件照片。
const kindSaved = computed(
  () =>
    !data.value.allowed.includes('identity.kind') ||
    Boolean(view.value?.values?.['identity.kind']),
);
// 提交按钮不能点时，旁边写清还差什么。
const consentHint = computed(() => {
  if (missing.value.length > 0)
    return text('fillFirst', { count: missing.value.length });
  if (confirmKeys.value.some((key) => !checked.value.includes(key)))
    return text('checkFirst');
  return truth.value ? '' : text('agreeFirst');
});
const offer = computed(() => offerRows(view.value?.offer));
const summary = computed(() =>
  offer.value
    .filter((row) =>
      ['company', 'position', 'start', 'store'].includes(row.key),
    )
    .map((row) => row.value)
    .join(' · '),
);
// 进度及历史只显示本人公开的内容。
const history = computed(
  () =>
    view.value?.records
      ?.map((row, key) => ({
        key,
        text: personnelLabel('action', row.action ?? ''),
        time: displayTime(row.at),
      }))
      .reverse() ?? [],
);
const editFields = computed(() =>
  entryFields(data.value).some((row) => row.editable),
);
const editMaterials = computed(() =>
  entryMaterials(data.value).some((row) => row.editable),
);
const comparison = computed(() =>
  conflict.value.map((row) => ({
    label: entryLabel(row.key),
    before: entryValue(row.key, row.before),
    after: entryValue(row.key, row.after),
  })),
);
const state = computed(() => {
  if (view.value) return 'ready';
  if (busy.value || !opened.value) return 'loading';
  return failure.value ? 'failed' : 'empty';
});
// 不将大整数总数转成浮点数。
const more = computed(
  () =>
    /^\d+$/.test(total.value) &&
    BigInt(page.value) * BigInt(20) < BigInt(total.value),
);
const options = computed(() =>
  ids.value.map((value, index) => ({
    value,
    label: $t('myEntry.entry', { n: (page.value - 1) * 20 + index + 1 }),
  })),
);
// 交上去以后才说明后面几步会看到什么。
const waitingForHr = computed(
  () => !writable.value && view.value?.stage === 'VERIFY',
);
const showForm = computed(
  () => writable.value && (step.value > 0 || supplement.value),
);
// 填写分三步，提交以后按公司的办理进度显示。
// 填写和照片两步各自还差没差，走过去但没填齐的不打勾。
const unfinished = computed(() => {
  const photos = new Set<string>(
    entryMaterials(data.value).map((row) => row.category),
  );
  return [false, true].map((photo) =>
    missing.value.some((key) => photos.has(key) === photo),
  );
});
const steps = computed(() => {
  const own = showForm.value && !supplement.value;
  const keys = own
    ? ['fillProfile', 'addPhotos', 'review']
    : ['fill', 'verify', 'approval', 'arrival', 'joined'];
  const now = own ? step.value - 1 : entryProgress(view.value?.stage);
  return keys.map((key, index) => ({
    key,
    title: entryLabel(key),
    state:
      own && index < now && unfinished.value[index]
        ? 'wait'
        : phase(index, now),
  }));
});
const cleared = computed(() =>
  Object.entries(view.value?.cleared ?? {}).map(([key, value]) => ({
    key,
    label: entryLabel(key),
    value,
  })),
);
const status = computed(() =>
  view.value?.stage === 'APPROVING' ? 'PENDING' : view.value?.stage,
);
// 其他阶段由后台的说明文字解释，不另加状态。
const stage = computed(() =>
  [
    'ARRIVAL',
    'CANCELLED',
    'FILL',
    'PENDING',
    'RETURNED',
    'SUPPLEMENT',
    'VERIFY',
  ].includes(status.value ?? '')
    ? personnelLabel('progress', status.value ?? '')
    : '',
);
const title = computed(() => {
  if (!view.value) return entryLabel('title');
  return showForm.value && !supplement.value
    ? entryLabel('fillTitle')
    : entryTitle(view.value, view.value.values?.name);
});
const terminal = computed(() =>
  ['CANCELLED', 'TERMINATED'].includes(status.value ?? ''),
);

// 当前一步之前的都办完了，之后的还没到。
function phase(index: number, now: number): 'done' | 'now' | 'wait' {
  if (index === now) return 'now';
  return index < now ? 'done' : 'wait';
}

// 首页和外部链接统一先查询本人授权列表。
async function open(id?: string, paging = page.value) {
  if (blocked.value || !(await leave.ask())) return;
  reset();
  await flow.load(id, paging);
  showReview();
}

// 读取失败只重试原选择，不从第一页的历史单开始。
async function retry() {
  if (blocked.value) return;
  await flow.retry();
  showReview();
}

// 核对窗口跟随重新授权后的当前单。
function showReview() {
  const row = view.value;
  dateOpen.value = Boolean(
    row?.offer?.previousStart && row.offer.previousStart !== row.offer.start,
  );
  answerOpen.value = can('CONFIRM') && !dateOpen.value;
}

// 答复会更新版本并卸载旧弹窗，父页面负责收起新版本的核对窗。
async function answer(fields?: string[], reason?: string) {
  const accepted = await flow.answer(fields, reason);
  // 没有办成的原因写在页面上方，收起窗口才看得到，写好的说明还留着。
  if (accepted || failure.value) answerOpen.value = false;
  if (!accepted) await surface();
  return accepted;
}

// 页面重开时只接受当前本人单号，不能跳到他人单据。
async function initial() {
  const id = route.query.caseId;
  await open(typeof id === 'string' ? id : undefined, 1);
  opened.value = true;
}

// 内部返回和浏览器返回采用同一份离开确认。
async function back() {
  if (blocked.value || !(await leave.ask())) return;
  flow.values.value = { ...view.value?.values };
  reset();
  await top();
}

// 撤权、换单和关闭时清除所有临时窗口。
function reset() {
  step.value = 0;
  visited.value = false;
  dateOpen.value = false;
  answerOpen.value = false;
  submitOpen.value = false;
  truth.value = false;
  checked.value = [];
  void leave.choose('cancel');
}
onPersonnelClear(reset);

// 换一步时回到页面开头，读屏也从头读。
async function top() {
  await nextTick();
  root.value?.scrollIntoView({ block: 'start' });
  root.value?.focus({ preventScroll: true });
}

// 主按钮在页面底部，没有办成的说明在上方，要把它带到眼前。
async function surface() {
  await nextTick();
  // 找得出是哪一项时，光标已经带到那一项，不再把页面拉回上方。
  if (Object.keys(mistakes.value).length > 0) return;
  root.value
    ?.querySelector('.my-entry-trouble')
    ?.scrollIntoView({ block: 'center' });
}

// 办成了说一声，没办成把原因带到眼前。
async function act(run: () => boolean | Promise<boolean>, done = '') {
  const accepted = await run();
  if (!accepted) await surface();
  else if (done) showToast(text(done));
  return accepted;
}

// 显式保存允许半途退出，失败继续保留现值。
function save() {
  return act(flow.save, 'savedToast');
}

// 飞书手机里切到别的应用时存一次。照片传到一半时不存，免得单据换版本后要重传。
const sending = ref(0); // 正在传的分块数
useAutosave(
  () =>
    isFeishuPhone() &&
    sending.value === 0 &&
    dirty.value &&
    !blocked.value &&
    can('SAVE'),
  flow.save,
  (saved) => {
    showToast(text(saved ? 'autosaved' : 'autosaveFailed'));
    if (!saved) void surface();
  },
);

// 补交时没有单独的返回按钮，有没保存的内容时也让返回键先提醒。
useBackLayer(() => supplement.value && dirty.value, back);

// 返回可修改步骤时需重新确认。
async function go(next: number) {
  if (blocked.value) return;
  // 先保存本人的证件类型，上传槽位以回读后的版本为准。失败停在资料页。
  if (step.value === 1 && next === 2 && dirty.value && !(await save())) return;
  step.value = next;
  truth.value = false;
  if (next === 3) visited.value = true;
  await top();
}

// 按名称找到页面上的那一项。
function item(key: string) {
  return [
    ...(root.value?.querySelectorAll<HTMLElement>('[data-entry]') ?? []),
  ].find((el) => el.dataset.entry === key);
}

// 先切换到对应步骤，再将光标移到具体一项。
async function locate(key: string) {
  const next = stepFor(key);
  if (!supplement.value && step.value !== next) await go(next);
  await nextTick();
  const row = item(key);
  row?.scrollIntoView({ block: 'center' });
  const control = 'input:not([type=file]),button';
  (row?.querySelector<HTMLElement>(control) ?? row)?.focus();
}

// 从缺项清单跳过去时，同时标出其他没填的。
function focus(key: string) {
  visited.value = true;
  return locate(key);
}

// 传好一份说一声。首页上这一份会换到已经交的那一组，光标跟过去。
async function upload(...part: Parameters<typeof flow.upload>) {
  sending.value++;
  const receipt = await flow.upload(...part).finally(() => sending.value--);
  if (part[1].phase !== 'ATTACH') return receipt;
  showToast(text('handedToast', { name: entryLabel(part[0]) }));
  await nextTick();
  if (document.activeElement === document.body)
    item(part[0])?.focus({ preventScroll: true });
  return receipt;
}

// 提交只使用最后确认过的草稿与只读版本。
async function submit() {
  submitOpen.value = false;
  if (await act(flow.declare, 'submittedToast'))
    await settled('DeclareMyEntry');
}

// 补查或再送成功后，按原来办的事收尾。
const done: Record<string, string> = {
  DeclareMyEntry: 'submittedToast',
  SaveMyEntry: 'savedToast',
};

// 提交和答复办成后回到首页，保存留在原处接着填。
async function settled(method: string) {
  if (!['AnswerMyEntry', 'DeclareMyEntry'].includes(method)) return;
  reset();
  await top();
}

// 已查明没有送到，原样再送一次。
async function resend() {
  const method = unsent.value?.method ?? '';
  if (await act(flow.resend, done[method])) await settled(method);
}

// 先查上次到底有没有办成，不重复办理。
async function query() {
  const method = flow.sent.value?.method ?? '';
  const landed = await act(async () => {
    await flow.lookup();
    return !pending.value && !failure.value;
  }, done[method]);
  if (landed) await settled(method);
}

// 保存没通过时把光标带到第一处要改的地方。
watch(
  () => invalid.value && !busy.value,
  (wrong) => {
    const key = wrong ? Object.keys(mistakes.value)[0] : undefined;
    located.value = Boolean(key);
    if (key) void locate(key);
  },
);

// 用户核对双方差异后，才能选择是否保留仍有权修改的草稿。
function resolve(keep: boolean) {
  if (!keep) flow.values.value = { ...view.value?.values };
  conflict.value = [];
  failure.value = '';
}

// 刷新和关闭浏览器时由浏览器展示原生离开确认。
function protect(event: BeforeUnloadEvent) {
  if (!dirty.value) return;
  event.preventDefault();
  event.returnValue = '';
}
onBeforeRouteLeave(() => !busy.value && leave.ask());
onMounted(() => {
  window.addEventListener('beforeunload', protect);
  void initial();
});
// 失活时清场，再次打开使用后端已存内容。
let inactive = false;
onDeactivated(() => {
  inactive = true;
  reset();
  flow.clear();
});
onActivated(() => {
  if (inactive) void initial();
  inactive = false;
});
onScopeDispose(() => {
  window.removeEventListener('beforeunload', protect);
  flow.clear();
});
// 变更网址不会继续显示旧单。
watch(
  () => route.query.caseId,
  () => void initial(),
);
</script>

<template>
  <Page auto-content-height content-class="p-0">
    <main ref="root" class="my-entry" tabindex="-1">
      <!-- 没有单据可看时也有标题，说清是没有、没读到还是不能看。 -->
      <OsPage v-if="!view" :title="title">
        <!-- 原单失权后不再重试，只有本人选择返回才重新打开首页。 -->
        <OsNotice v-if="inaccessible" kind="bad">
          {{ failure }}
          <template #action>
            <a-button @click="open(undefined, 1)">
              {{ $t('myEntry.back') }}
            </a-button>
          </template>
        </OsNotice>
        <OsState
          v-else-if="state === 'failed'"
          kind="failed"
          :title="text('formName')"
          @retry="retry"
        >
          <p>{{ failure }}</p>
        </OsState>
        <OsState
          v-else
          :kind="state === 'loading' ? 'loading' : 'empty'"
          :title="$t('myEntry.empty')"
        />
      </OsPage>
      <template v-else>
        <OsPage
          :back="showForm && !supplement ? $t('myEntry.back') : undefined"
          :title="title"
          @back="back"
        >
          <template #description>
            <!-- 首页先说几号前交齐、还差几项，提交后说到哪一步。 -->
            <template v-if="showForm">
              <span v-if="supplement">{{ $t('myEntry.supplyIntro') }}</span>
              <span v-else-if="summary">
                {{ summary }} · {{ $t('myEntry.dateNote') }}
              </span>
            </template>
            <template v-else-if="writable">
              <span v-if="view.offer?.start" class="my-entry-due">
                {{ text('due', { start: view.offer.start }) }}
              </span>
              <span v-if="tally.total > 0">
                {{ text(tally.left > 0 ? 'counted' : 'complete', tally) }}
              </span>
            </template>
            <!-- 一步一步填的时候只留要填的内容，这些在首页都有。 -->
            <span v-if="!showForm || supplement" class="my-entry-facts">
              <OsStatus v-if="stage">{{ stage }}</OsStatus>
              <span v-if="view.staff">
                {{ $t('myEntry.staff') }} · {{ view.staff }}
              </span>
              <span v-if="view.handler">
                {{ $t('myEntry.handler') }} · {{ view.handler }}
              </span>
            </span>
          </template>
          <!-- 多张单据切换前先处理当前草稿。 -->
          <template v-if="ids.length > 1 || page > 1 || more" #actions>
            <a-button v-if="page > 1" @click="open(undefined, page - 1)">
              {{ $t('myEntry.pagePrevious') }}
            </a-button>
            <a-select
              v-if="ids.length > 1"
              :aria-label="$t('myEntry.select')"
              :disabled="blocked"
              :options="options"
              :value="view.caseId"
              class="min-w-32"
              @change="(id: string) => open(id)"
            />
            <a-button v-if="more" @click="open(undefined, page + 1)">
              {{ $t('myEntry.pageNext') }}
            </a-button>
          </template>
          <template v-if="!terminal && (showForm || !writable)" #top>
            <OsSteps
              class="my-entry-steps"
              :label="text(showForm && !supplement ? 'steps' : 'stages')"
              :steps="steps"
            />
          </template>
          <!-- 没有办成的说明、两边不一样的内容都放在最前面。 -->
          <div
            v-if="notice || comparison.length > 0"
            class="my-entry-trouble my-entry-stack"
          >
            <EntryTrouble
              :busy="busy"
              :message="notice"
              :pending="pending"
              :unsent="Boolean(unsent)"
              @lookup="query"
              @resend="resend"
            />
            <EntryConflict :rows="comparison" @choose="resolve" />
          </div>
          <OsNotice v-if="view.message && !writable">
            {{ view.message }}
          </OsNotice>
          <OsNotice
            v-if="
              answerInfo && !terminal && (answerInfo.time || answerInfo.status)
            "
          >
            <div class="my-entry-facts">
              <span v-if="answerInfo.time">
                {{ $t('myEntry.proxyAt') }} {{ answerInfo.time }}
              </span>
              <span v-if="answerInfo.status">{{ answerInfo.status }}</span>
            </div>
          </OsNotice>
          <!-- 首次打开、提交后和代录中共用本人首页。 -->
          <template v-if="!showForm && !terminal">
            <template v-if="writable">
              <EntryHome
                :data="data"
                :disabled="blocked"
                :kind-saved="kindSaved"
                :send="upload"
                :sources="sources"
                :version="view.version"
                @both="both = $event"
                @open="go"
              />
              <OsCard :title="text('stages')">
                <OsSteps :label="text('stages')" :steps="steps" />
              </OsCard>
            </template>
            <!-- 提交以后只能看，写清要不要补交。 -->
            <template v-else>
              <OsNotice v-if="view.stage === 'VERIFY'">
                <div>{{ $t('myEntry.readOnly') }}</div>
                <div>{{ text('noMore') }}</div>
              </OsNotice>
              <div v-if="canAnswer">
                <a-button type="primary" @click="answerOpen = true">
                  {{ $t('myEntry.recheck') }}
                </a-button>
              </div>
              <EntryReview
                :key="view.version"
                :data="data"
                :sources="sources"
              />
            </template>
            <!-- 办过什么、什么时候办的。 -->
            <OsCard v-if="history.length > 0" :title="$t('personnel.history')">
              <OsTimeline :label="$t('personnel.history')" :rows="history" />
            </OsCard>
          </template>
          <!-- 本人资料、材料与提交。一步一屏。 -->
          <div v-if="showForm" class="my-entry-form my-entry-stack">
            <OsNotice v-if="confirmKeys.length > 0">
              {{ $t('myEntry.readonlyHint') }}
            </OsNotice>
            <EntryMissing :keys="missing" :open="visited" @go="focus" />
            <EntryRecognition :data="data" @edit="focus" />
            <!-- 补交时只开放退回的几项，一页填完。 -->
            <EntryCorrections
              v-if="supplement"
              :data="data"
              :disabled="blocked"
              :errors="errors"
              :mistakes="mistakes"
              :original="view.values"
              :send="upload"
              :sources="sources"
              :version="view.version"
              @both="both = $event"
              @change="flow.change"
            />
            <template v-else-if="step === 1">
              <EntryProfile
                :data="data"
                :errors="errors"
                :mistakes="mistakes"
                @change="flow.change"
              />
              <OsCard :title="$t('myEntry.audience')">
                {{ $t('myEntry.audienceText') }} {{ view.handler }}
              </OsCard>
            </template>
            <!-- 第二步只传照片和材料。 -->
            <template v-else-if="step === 2">
              <EntryFixed :data="data" />
              <EntryMaterials
                :data="data"
                :disabled="blocked"
                :errors="errors"
                :send="upload"
                :sources="sources"
                :version="view.version"
                @both="both = $event"
              />
              <EntryDrop
                :data="data"
                :disabled="blocked"
                :send="upload"
                :version="view.version"
              />
            </template>
            <!-- 第三步从头看一遍，不对的点修改回去改。 -->
            <template v-else>
              <p class="my-entry-note">{{ text('reviewHint') }}</p>
              <EntryReview
                :key="view.version"
                :data="data"
                :edit-photos="editMaterials"
                :edit-profile="editFields"
                :sources="sources"
                @edit="go"
              />
            </template>
            <EntryOffer
              v-if="supplement"
              :handler="view.handler"
              :rows="offer"
            />
            <!-- 必填缺项、声明和逐项重认一起决定能否提交。 -->
            <EntryConsent
              v-if="canSubmit && (step === 3 || supplement)"
              v-model:checked="checked"
              v-model:open="submitOpen"
              v-model:truth="truth"
              :busy="busy"
              :disabled="blocked || !ready"
              :hint="consentHint"
              :keys-to-check="confirmKeys"
              :reasons="view.reasons"
              :supplement="supplement"
              @previous="go(2)"
              @submit="submit"
            >
              <template #dispute>
                <a-button v-if="can('DISPUTE')" @click="answerOpen = true">
                  {{ $t('myEntry.dispute') }}
                </a-button>
              </template>
              <template #save>
                <a-button
                  v-if="can('SAVE') && supplement"
                  :disabled="blocked"
                  @click="save"
                >
                  {{ $t('myEntry.save') }}
                </a-button>
              </template>
            </EntryConsent>
            <!-- 前两步底部只有往前、往后和保存。 -->
            <EntryBar v-else>
              <template v-if="dirty" #note>
                {{ $t('myEntry.unsaved') }}
              </template>
              <a-button v-if="step === 2" :disabled="blocked" @click="go(1)">
                {{ $t('myEntry.previousStep') }}
              </a-button>
              <a-button
                v-if="can('SAVE') && (step === 1 || dirty)"
                :disabled="blocked"
                @click="save"
              >
                {{ $t('myEntry.save') }}
              </a-button>
              <!-- 往后走是主要操作，往前和保存都是次要的。 -->
              <a-button
                v-if="step === 1 || canSubmit"
                :disabled="blocked"
                type="primary"
                @click="go(step + 1)"
              >
                {{ entryLabel(step === 1 ? 'nextUpload' : 'nextSubmit') }}
              </a-button>
            </EntryBar>
          </div>
          <!-- 资料清除后只显示接口提供的状态和日期。 -->
          <OsCard v-if="cleared.length > 0" :title="$t('myEntry.cleared')">
            <OsFacts :rows="cleared" />
          </OsCard>
          <!-- 用工安排和后面几步放右边，手机上排到最后。 -->
          <template
            v-if="!showForm && !terminal && (offer.length > 0 || waitingForHr)"
            #aside
          >
            <EntryOffer :handler="view.handler" :rows="offer" />
            <EntryFollowup v-if="waitingForHr" />
          </template>
        </OsPage>
        <!-- 没交齐时按钮直接写还差几项，不让人点了才知道。 -->
        <EntryBar v-if="canSubmit && !showForm" class="my-entry-home-bar">
          <a-button
            class="entry-bar-main"
            :disabled="tally.left > 0 || blocked"
            :type="tally.left > 0 ? 'default' : 'primary'"
            @click="go(3)"
          >
            {{
              tally.left > 0
                ? text('remaining', { count: tally.left })
                : $t('myEntry.review')
            }}
          </a-button>
        </EntryBar>
        <!-- 代录的资料由本人核对后答复。 -->
        <EntryAnswer
          v-if="canAnswer"
          :key="view.version"
          v-model:open="answerOpen"
          :actions="view.actions ?? []"
          :answer="answer"
          :busy="blocked"
          :data="data"
          :sources="sources"
        >
          <p>{{ summary }}</p>
        </EntryAnswer>
        <!-- 入职日期改过时先说明，再继续办理。 -->
        <AModal
          v-model:open="dateOpen"
          :footer="null"
          :title="$t('myEntry.dateChange')"
        >
          <div class="my-entry-stack">
            <div>
              {{ $t('myEntry.before') }} · {{ view.offer?.previousStart }}
            </div>
            <div>{{ $t('myEntry.now') }} · {{ view.offer?.start }}</div>
            <div>{{ $t('myEntry.kept') }}</div>
            <div>
              <a-button
                type="primary"
                @click="
                  dateOpen = false;
                  answerOpen = can('CONFIRM');
                "
              >
                {{ $t('myEntry.gotIt') }}
              </a-button>
            </div>
          </div>
        </AModal>
      </template>
      <!-- 应用内导航支持保存再离开与放弃草稿。 -->
      <AModal
        :footer="null"
        :open="leave.open.value"
        :title="$t('myEntry.unsaved')"
        @cancel="leave.choose('cancel')"
      >
        <div class="my-entry-stack">
          <div>{{ $t('myEntry.leaveText') }}</div>
          <div class="my-entry-choices">
            <a-button :disabled="busy" @click="leave.choose('discard')">
              {{ $t('myEntry.leave') }}
            </a-button>
            <a-button
              :disabled="blocked"
              type="primary"
              @click="leave.choose('save')"
            >
              {{ $t('myEntry.saveLeave') }}
            </a-button>
          </div>
        </div>
      </AModal>
    </main>
  </Page>
</template>

<style scoped>
/* 底栏的高度由外框留出，这里再留一份，按钮就会悬在半空。 */
.my-entry {
  min-height: 100%;
  background: var(--os-bg);
  outline: none;
}

.my-entry-stack {
  display: flex;
  flex-direction: column;
  gap: var(--os-s4);
}

/* 表单太宽时名称和内容离得远，不好对着看。 */
.my-entry-form {
  width: 100%;
  max-width: 880px;
}

/* 滚到底时按钮贴着底边，不在下面留一条空白。 */
.my-entry-form > :deep(.entry-bar) {
  margin-bottom: calc(-1 * var(--os-s7));

  @media (width <= 760px) {
    margin-bottom: calc(-1 * var(--os-s6));
  }
}

/* 步骤、小字说明和并排按钮。 */
.my-entry-steps {
  margin-bottom: var(--os-s4);
}

/* 两句话之间留一点空，英文句号后面不会贴在一起。 */
.my-entry-due {
  margin-inline-end: var(--os-s1);
}

.my-entry-facts {
  display: flex;
  flex-wrap: wrap;
  gap: 2px var(--os-s4);
  align-items: center;
}

.my-entry-note {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.my-entry-choices {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
}

/* 首页的按钮和上面的内容左右对齐。 */
.my-entry-home-bar {
  max-width: 1440px;
  padding: var(--os-s3) var(--os-s6);
  margin: 0 auto;

  @media (width <= 760px) {
    padding: var(--os-s3) var(--os-s4);
  }
}
</style>
