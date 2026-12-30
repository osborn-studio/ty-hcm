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

import { Alert as AAlert, Modal as AModal, notification } from 'ant-design-vue';

import { onPersonnelClear } from '#/api';
import {
  PersonnelCompare,
  PersonnelHistory,
  PersonnelState,
  PersonnelSteps,
  PersonnelTag,
} from '#/views/app/personnel/shared';

import { displayTime, entryProgress, offerRows, stepFor } from './display';
import EntryAnswer from './entry-answer.vue';
import EntryConsent from './entry-consent.vue';
import EntryCorrections from './entry-corrections.vue';
import EntryDrop from './entry-drop.vue';
import EntryFollowup from './entry-followup.vue';
import EntryOffer from './entry-offer.vue';
import EntryReview from './entry-review.vue';
import EntryTasks from './entry-tasks.vue';
import { leaveDecision } from './leave';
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
import { useMyEntry } from './workflow';

import './entry.css';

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
  inaccessible,
  pending,
  confirmKeys,
  ready,
} = flow;
const step = ref(0); // 零是本人首页
const dateOpen = ref(false); // 日期变化
const answerOpen = ref(false); // 代录核对
const submitOpen = ref(false); // 最后一次确认
const visited = ref(false); // 显示缺项
const leave = leaveDecision(dirty, flow.save);
const root = ref<HTMLElement>(); // 定位当前单据内的缺项
const formSteps = computed(() =>
  ['fillProfile', 'addPhotos', 'review'].map((key) => entryLabel(key)),
);
const stages = computed(() =>
  ['fill', 'verify', 'approval', 'arrival', 'joined'].map((key) =>
    entryLabel(key),
  ),
);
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
      ?.map((row) => ({ at: displayTime(row.at), action: row.action }))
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
  if (busy.value) return 'loading';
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
const showForm = computed(
  () => writable.value && (step.value > 0 || supplement.value),
);
const cleared = computed(() => Object.entries(view.value?.cleared ?? {}));
const status = computed(() =>
  view.value?.stage === 'APPROVING' ? 'PENDING' : view.value?.stage,
);
const terminal = computed(() =>
  ['CANCELLED', 'TERMINATED'].includes(status.value ?? ''),
);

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
  if (accepted) answerOpen.value = false;
  return accepted;
}

// 页面重开时只接受当前本人单号，不能跳到他人单据。
function initial() {
  const id = route.query.caseId;
  return open(typeof id === 'string' ? id : undefined, 1);
}

// 内部返回和浏览器返回采用同一份离开确认。
async function back() {
  if (blocked.value || !(await leave.ask())) return;
  flow.values.value = { ...view.value?.values };
  reset();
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

// 显式保存允许半途退出，失败继续保留现值。
async function save() {
  const result = await flow.save();
  if (result) notification.success({ message: $t('myEntry.saved') });
  return result;
}

// 返回可修改步骤时需重新确认。
async function go(next: number) {
  if (blocked.value) return;
  // 先保存本人的证件类型，上传槽位以回读后的版本为准。失败停在资料页。
  if (step.value === 1 && next === 2 && dirty.value && !(await flow.save()))
    return;
  step.value = next;
  truth.value = false;
  if (next === 3) visited.value = true;
}

// 先切换到对应步骤，再将光标移到具体缺项。
async function focus(key: string) {
  visited.value = true;
  if (!supplement.value) await go(stepFor(key));
  await nextTick();
  const item = [
    ...(root.value?.querySelectorAll<HTMLElement>('[data-entry]') ?? []),
  ].find((el) => el.dataset.entry === key);
  item?.scrollIntoView({ block: 'center' });
  (item?.querySelector<HTMLElement>('input,button') ?? item)?.focus();
}

// 提交只使用最后确认过的草稿与只读版本。
async function submit() {
  submitOpen.value = false;
  if (await flow.declare()) reset();
}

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
  <Page auto-content-height>
    <main ref="root" class="my-entry">
      <!-- 原单失权后不再重试，只有本人选择返回才重新打开首页。 -->
      <div v-if="inaccessible" role="alert" class="py-8 text-center">
        {{ failure }}
        <a-button type="link" @click="open(undefined, 1)">
          {{ $t('myEntry.back') }}
        </a-button>
      </div>
      <PersonnelState
        v-else
        :state="state"
        :message="failure"
        :empty-text="$t('myEntry.empty')"
        @retry="retry"
      >
        <template v-if="view">
          <header>
            <a-button v-if="step && !supplement" type="link" @click="back">
              ‹ {{ $t('myEntry.back') }}
            </a-button>
            <h2 v-if="showForm">
              {{ entryLabel(supplement ? 'supply' : 'fillTitle') }}
            </h2>
            <h2 v-else>
              {{
                data.values.name
                  ? $t('myEntry.greeting', { name: data.values.name })
                  : $t('myEntry.cardTitle')
              }}
            </h2>
            <PersonnelTag
              v-if="
                [
                  'FILL',
                  'VERIFY',
                  'PENDING',
                  'SUPPLEMENT',
                  'ARRIVAL',
                  'CANCELLED',
                  'RETURNED',
                ].includes(status ?? '')
              "
              :value="status"
            />
            <span v-if="view.staff">
              {{ $t('myEntry.staff') }} · {{ view.staff }}
            </span>
            <span v-if="view.handler" class="text-muted-foreground ml-auto">
              {{ $t('myEntry.handler') }} · {{ view.handler }}
            </span>
            <!-- 多张单据切换前先处理当前草稿。 -->
            <a-button v-if="page > 1" @click="open(undefined, page - 1)">
              {{ $t('myEntry.pagePrevious') }}
            </a-button>
            <a-select
              v-if="ids.length > 1"
              :aria-label="$t('myEntry.select')"
              :options="options"
              :value="view.caseId"
              :disabled="blocked"
              class="min-w-32"
              @change="(id: string) => open(id)"
            />
            <a-button v-if="more" @click="open(undefined, page + 1)">
              {{ $t('myEntry.pageNext') }}
            </a-button>
          </header>
          <PersonnelSteps
            v-if="!terminal"
            :steps="showForm && !supplement ? formSteps : stages"
            :current="
              showForm && !supplement ? step - 1 : entryProgress(view.stage)
            "
          />
          <AAlert
            v-if="view.message && !writable"
            type="info"
            show-icon
            :message="view.message"
          />
          <div
            v-if="answerInfo && !terminal"
            class="paper flex flex-wrap gap-4"
          >
            <span v-if="answerInfo.time">
              {{ $t('myEntry.proxyAt') }} {{ answerInfo.time }}
            </span>
            <span v-if="answerInfo.status">{{ answerInfo.status }}</span>
          </div>
          <AAlert v-if="failure" type="warning" show-icon :message="failure" />
          <a-button v-if="pending" :loading="busy" @click="flow.lookup">
            {{ $t('myEntry.query') }}
          </a-button>
          <a-card v-if="comparison.length > 0" :title="$t('myEntry.latest')">
            <PersonnelCompare :rows="comparison" conflict />
            <a-space class="mt-4">
              <a-button @click="resolve(false)">
                {{ $t('myEntry.discard') }}
              </a-button>
              <a-button type="primary" @click="resolve(true)">
                {{ $t('myEntry.retain') }}
              </a-button>
            </a-space>
          </a-card>
          <!-- 首次打开、提交后和代录中共用本人首页。 -->
          <template v-if="!showForm && !terminal">
            <EntryTasks
              v-if="writable"
              :data="data"
              :can-submit="canSubmit"
              @open="go"
            />
            <AAlert
              v-else-if="view.stage === 'VERIFY'"
              show-icon
              :message="$t('myEntry.readOnly')"
            />
            <EntryOffer :rows="offer" :handler="view.handler" />
            <EntryReview
              v-if="!writable"
              :key="view.version"
              :data="data"
              :sources="sources"
            />
            <a-button
              v-if="canAnswer"
              type="primary"
              @click="answerOpen = true"
            >
              {{ $t('myEntry.recheck') }}
            </a-button>
            <div v-if="history.length > 0" class="bg-card rounded-md p-5">
              <PersonnelHistory :rows="history" />
            </div>
            <EntryFollowup v-if="!writable && view.stage === 'VERIFY'" />
          </template>
          <!-- 本人资料、材料与提交。 -->
          <template v-if="showForm">
            <AAlert
              v-if="summary && !supplement"
              type="info"
              show-icon
              :message="`${summary} · ${$t('myEntry.dateNote')}`"
            />
            <EntryOffer
              v-if="supplement"
              :rows="offer"
              :handler="view.handler"
            />
            <AAlert
              v-if="confirmKeys.length > 0"
              type="info"
              :message="$t('myEntry.readonlyHint')"
            />
            <div
              v-if="missing.length > 0"
              role="alert"
              class="paper text-destructive"
            >
              {{ $t('myEntry.missingList', { count: missing.length }) }}
              <a-button
                v-for="key in missing"
                :key="key"
                size="small"
                @click="focus(key)"
              >
                {{ entryLabel(key) }}
              </a-button>
            </div>
            <EntryRecognition :data="data" @edit="focus" />
            <EntryCorrections
              v-if="supplement"
              :key="view.version"
              :sources="sources"
              :data="data"
              :original="view.values"
              :send="flow.upload"
              :errors="errors"
              @change="flow.change"
              @both="both = $event"
            />
            <template v-else-if="step === 1">
              <EntryProfile
                :data="data"
                :errors="errors"
                @change="flow.change"
              />
              <a-card :title="$t('myEntry.audience')" :bordered="false">
                {{ $t('myEntry.audienceText') }} {{ view.handler }}
              </a-card>
            </template>
            <EntryMaterials
              v-else-if="step === 2"
              :key="view.version"
              :sources="sources"
              :data="data"
              :send="flow.upload"
              :errors="errors"
              @both="both = $event"
            />
            <EntryReview
              v-else
              :key="view.version"
              :sources="sources"
              :data="data"
              :edit-profile="editFields"
              :edit-photos="editMaterials"
              @edit="go"
            />
            <EntryDrop
              v-if="step === 2 && !supplement && !blocked"
              :data="data"
              :send="flow.upload"
            />
            <!-- 必填缺项、声明和逐项重认一起决定能否提交。 -->
            <EntryConsent
              v-if="canSubmit && (step === 3 || supplement)"
              v-model:truth="truth"
              v-model:checked="checked"
              v-model:open="submitOpen"
              :keys-to-check="confirmKeys"
              :reasons="view.reasons"
              :disabled="blocked || !ready"
              :busy="busy"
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
            <footer v-else>
              <a-button v-if="step === 2" :disabled="blocked" @click="go(1)">
                {{ $t('myEntry.previousStep') }}
              </a-button>
              <a-button v-if="can('SAVE')" :disabled="blocked" @click="save">
                {{ $t('myEntry.save') }}
              </a-button>
              <a-button
                v-if="step === 1 || canSubmit"
                type="primary"
                :disabled="blocked"
                @click="go(step + 1)"
              >
                {{ entryLabel(step === 1 ? 'nextUpload' : 'nextSubmit') }}
              </a-button>
              <span v-if="dirty" class="text-orange-600">{{
                $t('myEntry.unsaved')
              }}</span>
            </footer>
          </template>
          <!-- 资料清除后只显示接口提供的状态和日期。 -->
          <a-card v-if="cleared.length > 0" :title="$t('myEntry.cleared')">
            <p v-for="[key, value] in cleared" :key="key">
              {{ entryLabel(key) }} · {{ value }}
            </p>
          </a-card>
          <EntryAnswer
            v-if="canAnswer"
            :key="view.version"
            :sources="sources"
            v-model:open="answerOpen"
            :data="data"
            :actions="view.actions ?? []"
            :answer="answer"
            :busy="blocked"
          >
            <p>{{ summary }}</p>
          </EntryAnswer>
          <AModal
            v-model:open="dateOpen"
            :title="$t('myEntry.dateChange')"
            :footer="null"
          >
            <p>{{ $t('myEntry.before') }} · {{ view.offer?.previousStart }}</p>
            <p>{{ $t('myEntry.now') }} · {{ view.offer?.start }}</p>
            <p>{{ $t('myEntry.kept') }}</p>
            <a-button
              type="primary"
              @click="
                dateOpen = false;
                answerOpen = can('CONFIRM');
              "
            >
              {{ $t('myEntry.gotIt') }}
            </a-button>
          </AModal>
        </template>
      </PersonnelState>
      <!-- 应用内导航支持保存再离开与放弃草稿。 -->
      <AModal
        :open="leave.open.value"
        :title="$t('myEntry.unsaved')"
        :footer="null"
        @cancel="leave.choose('cancel')"
      >
        <p>{{ $t('myEntry.leaveText') }}</p>
        <a-space>
          <a-button :disabled="busy" @click="leave.choose('discard')">
            {{ $t('myEntry.leave') }}
          </a-button>
          <a-button
            type="primary"
            :disabled="blocked"
            @click="leave.choose('save')"
          >
            {{ $t('myEntry.saveLeave') }}
          </a-button>
        </a-space>
      </AModal>
    </main>
  </Page>
</template>
