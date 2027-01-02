<script setup lang="ts">
// 图 13～16 的单据核验、补交复核、审批与撤回。
import type { View } from './decision';

import {
  computed,
  nextTick,
  onMounted,
  onScopeDispose,
  ref,
  useTemplateRef,
  watch,
} from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { Modal as AModal } from 'ant-design-vue';

import { onPersonnelClear } from '#/api';
import { entryWarnings } from '#/views/app/my-entry/shared/fields';
import { entryLabel } from '#/views/app/my-entry/shared/labels';
import {
  PersonnelCompare,
  PersonnelPhoto,
  PersonnelReason,
  PersonnelState,
  PersonnelSteps,
  PersonnelTag,
} from '#/views/app/personnel/shared';

import OsCard from '../../../../components/os/os-card.vue';
import OsIcon from '../../../../components/os/os-icon.vue';
import OsNotice from '../../../../components/os/os-notice.vue';
import { unread } from '../arrival/display';
import EntryAction from '../entry-action.vue';
import CheckOverview from './check-overview.vue';
import { decide } from './decision';
import { field, label } from './display';
import { description, useReviewDrawer } from './drawer';
import ReviewRows from './review-rows.vue';

const props = defineProps<{ caseId: string }>();
const emit = defineEmits<{
  action: [action: 'EDIT_JOB' | 'EDIT_PROXY' | 'TAKEOVER', caseId: string];
  done: [];
}>();
// 只接受原单号
type External = 'EDIT_JOB' | 'EDIT_PROXY' | 'TAKEOVER';
const ui = useReviewDrawer(close);
const view = computed(() => ui.view);
const wrong = ref(false); // 经办核实异议结果
const reason = ref<InstanceType<typeof PersonnelReason>>();
const extra = ref<'CANCEL' | 'PAUSE'>(); // 复用原列表取消流程
const [Drawer, drawer] = useVbenDrawer({
  closeOnClickModal: false,
  onBeforeClose: () => !ui.busy,
  onOpenChange(open) {
    if (!open) {
      ui.clear();
      emit('done');
    }
  },
});

// 当前抽屉只响应原单号变化。
function close() {
  drawer.close();
}
function open() {
  ui.clear();
  extra.value = undefined;
  void ui.load(props.caseId);
}
onMounted(() => {
  drawer.open();
  open();
});
watch(() => props.caseId, open);
onScopeDispose(ui.clear);
onPersonnelClear(close);

// 转交给列表现有抽屉，不传资料和照片。
function action(key: External) {
  emit('action', key, props.caseId);
}

// 只按可见读数生成额外的差异对照，未展示的字段不进入表格。
function compare(row: View) {
  const data = {
    values: row.values ?? {},
    allowed: [],
    recognized: row.recognizedValues,
  };
  return entryWarnings(data).map((item) => ({
    label: field(item.key),
    text: $t('osEntry.verify.differ', {
      entered: item.value,
      recognized: item.recognized,
    }),
  }));
}
// 只列出填写和照片读数不同的项目。
const differences = computed(() => (view.value ? compare(view.value) : []));
const state = computed(() => {
  if (view.value) return 'ready';
  return ui.busy ? 'loading' : 'failed';
});
const canVerify = computed(() => ui.can('VERIFY') || ui.can('RETURN_FIELDS'));

// 没有可办的事也没有提醒时，不留一条空的操作条。
const footed = computed(
  () =>
    canVerify.value ||
    ui.can('SUBMIT') ||
    ui.can('WITHDRAW') ||
    Boolean(ui.errors) ||
    ui.saving,
);

// 逐项都已通过，只被编制、工号或审批人拦住时，后端不给送审动作。
// 按钮仍留在原处但不能点，经办人才知道下一步是什么、卡在哪里。
const held = computed(
  () =>
    canVerify.value &&
    !ui.can('SUBMIT') &&
    ui.check.blocked &&
    ui.summary.submit,
);

// 主按钮不能点时，写明还差几项结论或说明。
const progress = computed(() => {
  if (!canVerify.value || ui.saving) return '';
  const undecided = ui.rows.pending.filter(
    (row) => !ui.draft[row.item ?? '']?.choice,
  ).length;
  if (undecided > 0)
    return $t('osEntry.verify.undecided', { count: undecided });
  const unfinished = ui.summary.selected.filter(
    (row) => !decide(row, ui.draft[row.item ?? ''] ?? {}, ui.seen),
  ).length;
  return unfinished > 0
    ? $t('osEntry.verify.unfinished', { count: unfinished })
    : '';
});

// 别人改过资料时页面可能停在底部，把最新内容带到眼前。
const latest = useTemplateRef<HTMLElement>('latest');
watch(
  () => ui.conflict,
  async (conflict) => {
    if (!conflict) return;
    await nextTick();
    latest.value?.scrollIntoView?.({ block: 'start' });
  },
);
const unconfirmed = computed(
  () =>
    view.value?.mode === 'PROXY' && view.value.confirmation === '本人未确认',
);
const isReturn = computed(() => ui.intent === 'RETURN');
const isWithdraw = computed(() => ui.intent === 'WITHDRAW');
// 摘要没给姓名时用本人填写的姓名，都没有就不写。
// 待办里没有姓名时用本人填写的姓名。
const name = computed(
  () => view.value?.employeeName ?? view.value?.values?.name,
);
// 确认框标题跟着这次的动作变。
const title = computed(() => {
  const args = {
    name: view.value?.employeeName ?? '',
    count: ui.returns.length,
  };
  if (isReturn.value) return label('returnTitle', args);
  return label(isWithdraw.value ? 'withdrawTitle' : 'submitTitle', args);
});
const okText = computed(() => {
  if (isReturn.value) return label('returnOk');
  if (isWithdraw.value) return label('confirmWithdraw');
  return label(unconfirmed.value ? 'continue' : 'confirmSubmit');
});

// 后端保留的异议由当前经办人核实。
function resolve(value: boolean) {
  wrong.value = value;
  reason.value?.open();
}
const cancelTarget = computed(() => ({
  caseId: props.caseId,
  revisionNo: view.value?.revisionNo,
  version: view.value?.expectedVersion,
  generation: view.value?.generation?.toString(),
}));
</script>
<template>
  <Drawer
    :title="label('title')"
    class="w-full max-w-[1390px]"
    content-class="bg-background p-4"
    :footer="false"
  >
    <PersonnelState :state="state" :message="unread(ui.errors)" @retry="open">
      <div v-if="view" class="verify">
        <header class="verify-head">
          <a-button type="link" class="verify-back" @click="close">
            <OsIcon name="left" small />{{ label('back') }}
          </a-button>
          <strong v-if="name">{{ name }}</strong>
          <PersonnelTag :value="view.stage" />
        </header>
        <PersonnelSteps :current="ui.can('WITHDRAW') ? 3 : 2" />
        <!-- 结果没查清前只能查询，不能再办一次。 -->
        <OsNotice v-if="ui.pending" kind="warn">
          {{ label('waiting') }}
          <template #action>
            <a-button :loading="ui.busy" @click="ui.query">
              {{ label('query') }}
            </a-button>
          </template>
        </OsNotice>
        <!-- 别人改过时并列最新内容和自己选的结论，看过才能继续。 -->
        <section v-if="ui.conflict" ref="latest" class="verify-latest">
          <OsNotice kind="warn">{{ label('reviewAgain') }}</OsNotice>
          <PersonnelCompare conflict :rows="ui.differences" />
          <a-button @click="ui.accept">{{ label('accept') }}</a-button>
        </section>
        <!-- 审批退回后公司不可在原单上调整。 -->
        <OsCard v-if="view.stage === 'RETURNED'" :title="label('returned')">
          <OsNotice kind="bad">
            {{ view.approvalReason || $t('os.none') }}
          </OsNotice>
          <p class="verify-text">{{ label('returnedHint') }}</p>
          <a-button
            v-if="ui.can('CANCEL')"
            danger
            :disabled="ui.blocked"
            @click="extra = 'CANCEL'"
          >
            {{ label('cancelCase') }}
          </a-button>
        </OsCard>
        <OsCard v-if="view.dispute === 'CHECK'" :title="label('dispute')">
          <p class="verify-text">
            {{ view.disputed?.map((key) => field(key)).join(' · ') }}
          </p>
          <div class="verify-buttons">
            <a-button :disabled="ui.blocked" @click="resolve(false)">
              {{ label('right') }}
            </a-button>
            <a-button :disabled="ui.blocked" @click="resolve(true)">
              {{ label('wrong') }}
            </a-button>
          </div>
          <PersonnelReason
            ref="reason"
            :title="label('dispute')"
            :label="label('reason')"
            :consequence="label('resolve')"
            :save="(note) => ui.resolve(wrong, note)"
          />
        </OsCard>
        <OsNotice v-else-if="['ACCEPT', 'REOPEN'].includes(view.dispute ?? '')">
          {{ label(view.dispute ?? '') }}
        </OsNotice>
        <CheckOverview top :view="view" :busy="ui.blocked" />
        <OsNotice v-if="ui.rows.issues" kind="warn">
          {{ label('problem', { count: ui.rows.issues }) }}
        </OsNotice>
        <OsNotice v-if="view.recognitionMessage">
          {{ label('manual') }}
        </OsNotice>
        <!-- 宽屏照片留在左侧，核对每一项时都看得到。 -->
        <div :class="{ 'verify-pair': ui.photos.length > 0 }">
          <!-- 原件随单据版本换页，上一版凭据不可再用于通过。 -->
          <OsCard
            v-if="ui.photos.length > 0"
            class="verify-photos"
            :title="label(view.mode === 'PROXY' ? 'proxyPhotos' : 'photos')"
          >
            <p class="verify-text">{{ label('enlarge') }}</p>
            <div class="verify-files">
              <PersonnelPhoto
                v-for="photo in ui.photos"
                :key="
                  [view.target?.version, photo.assetId, photo.edition].join('/')
                "
                inline
                :label="entryLabel(photo.key)"
                :read="photo.read"
                :shown="photo.shown"
              />
            </div>
          </OsCard>
          <ReviewRows
            :view="view"
            :draft="ui.draft"
            :seen="ui.seen"
            :busy="ui.blocked || !canVerify"
            @retry="ui.retry"
          />
        </div>
        <!-- 两侧不同的项目再单独列一遍，方便逐条念给本人核实。 -->
        <details v-if="differences.length > 0" class="verify-differ">
          <summary>{{ label('compareTitle') }}</summary>
          <ul>
            <li v-for="row in differences" :key="row.label">
              <strong>{{ row.label }}</strong> {{ row.text }}
            </li>
          </ul>
        </details>
        <CheckOverview
          :view="view"
          :busy="ui.blocked"
          @action="action"
          @pause="extra = 'PAUSE'"
          @reload="open"
        />
        <!-- 保存失败写在按钮旁边，滚到哪里都看得到。 -->
        <footer v-if="footed" class="verify-foot">
          <OsNotice v-if="ui.errors" kind="bad" class="verify-failed">
            {{ ui.errors }}
            <!-- 结果没查清或别人改过时，不能说结论都还在。 -->
            <template v-if="!ui.pending && !ui.conflict">
              {{ $t('osEntry.verify.draftKept') }}
            </template>
          </OsNotice>
          <span v-if="ui.saving" role="status">{{ label('saving') }}</span>
          <span v-else-if="ui.summary.returns">
            {{ label('blockedReturns', { count: ui.summary.returns }) }}
          </span>
          <span v-if="progress">{{ progress }}</span>
          <span v-else-if="held && !ui.saving">
            {{ $t('osEntry.verify.held') }}
          </span>
          <div class="verify-buttons">
            <a-button
              v-if="canVerify"
              :type="ui.can('SUBMIT') || held ? 'default' : 'primary'"
              :disabled="
                ui.blocked ||
                !ui.summary.valid ||
                ui.summary.selected.length === ui.summary.returns
              "
              @click="ui.save"
            >
              {{ label('save') }}
            </a-button>
            <a-button
              v-if="ui.can('RETURN_FIELDS') && ui.summary.returns"
              :disabled="ui.blocked || !ui.summary.valid"
              @click="ui.request('RETURN')"
            >
              {{ label('sendBack', { count: ui.summary.returns }) }}
            </a-button>
            <a-button
              v-if="ui.can('SUBMIT') || held"
              type="primary"
              :disabled="
                held || ui.blocked || !ui.summary.submit || ui.check.blocked
              "
              @click="ui.request('SUBMIT')"
            >
              {{ label('submit') }}
            </a-button>
            <a-button
              v-if="ui.can('WITHDRAW')"
              :disabled="ui.blocked"
              @click="ui.request('WITHDRAW')"
            >
              {{ label('withdraw') }}
            </a-button>
          </div>
        </footer>
        <!-- 退回和送审均须经办人再次确认。 -->
        <AModal
          :open="Boolean(ui.intent)"
          :title="title"
          :ok-text="okText"
          :cancel-text="
            label(unconfirmed && ui.intent === 'SUBMIT' ? 'wait' : 'cancel')
          "
          :mask-closable="false"
          @cancel="ui.intent = undefined"
          @ok="ui.confirm"
        >
          <template v-if="isReturn">
            <p v-for="row in ui.returns" :key="row.name">
              <b>{{ row.name }}</b> · {{ row.note }}
            </p>
            <p>{{ label('returnEffect') }}</p>
          </template>
          <p v-else-if="isWithdraw">{{ label('withdrawEffect') }}</p>
          <template v-else>
            <p>{{ description(view) }}</p>
            <p v-if="ui.check.capacity">
              {{ label(ui.check.capacity.word, ui.check.capacity) }}
            </p>
            <OsNotice v-if="unconfirmed" kind="warn">
              {{ label('unconfirmed') }}
            </OsNotice>
            <p>{{ label('submitEffect') }}</p>
          </template>
        </AModal>
        <EntryAction
          v-if="extra"
          :row="cancelTarget"
          :action="extra"
          @close="extra = undefined"
          @done="close"
          @refresh="open"
        />
      </div>
    </PersonnelState>
  </Drawer>
</template>
<style scoped>
.verify,
.verify-latest {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--os-s3);
}

/* 返回、姓名和进度排成一行，手机上放不下就换行。 */
.verify-head {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s1) var(--os-s3);
  align-items: center;
}

.verify-head strong {
  font-size: var(--os-t-lg);
}

.verify-back {
  display: inline-flex;
  gap: var(--os-s1);
  align-items: center;
  padding-left: 0;
}

.verify-latest {
  justify-items: start;
}

.verify-latest > :not(button) {
  width: 100%;
}

.verify-text {
  margin: 0 0 var(--os-s2);
  color: var(--os-ink-2);
}

/* 提醒条后面的说明留出间隔。 */
.os-notice + .verify-text {
  margin-top: var(--os-s2);
}

.verify-files {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 260px), 1fr));
  gap: var(--os-s3);
  align-items: start;
}

.verify-pair {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--os-s3);

  @media (width >= 1280px) {
    grid-template-columns: 320px minmax(0, 1fr);
    align-items: start;
  }
}

/* 已通过的项目和待核项排在同一列。 */
.verify-pair > :not(.verify-photos) {
  @media (width >= 1280px) {
    grid-column: 2;
  }
}

/* 照片跟着滚动时排在操作条下面，不遮住还差几项的提示。 */
.verify-photos {
  @media (width >= 1280px) {
    position: sticky;
    top: 0;
    z-index: 9;
    grid-row: 1 / span 2;
    max-height: calc(100vh - 180px);
    overflow-y: auto;
  }
}

/* 放大的照片铺满画面，这时才压在操作条上面。 */
.verify-photos:has(.fixed) {
  z-index: 11;
}

.verify-differ {
  padding: var(--os-s1) 20px;
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);
}

.verify-differ summary {
  min-height: var(--os-ctl);
  padding: 10px 0;
  font-weight: var(--os-w-medium);
  cursor: pointer;
}

.verify-differ ul {
  padding: 0;
  margin: 0 0 var(--os-s2);
  list-style: none;
}

.verify-differ li {
  padding: var(--os-s1) 0;
  overflow-wrap: anywhere;
}

/* 底部操作条一直可见，手机上按钮平分宽度，放不下就换行。 */
.verify-foot {
  position: sticky;
  bottom: calc(-1 * var(--os-s4));
  z-index: 10;
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2) var(--os-s4);
  align-items: center;
  padding: var(--os-s3) 20px;
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);

  @media (width <= 760px) {
    padding: var(--os-s3);
  }
}

.verify-failed {
  flex: 1 0 100%;
}

.verify-buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
}

.verify-foot .verify-buttons {
  margin-left: auto;

  @media (width <= 760px) {
    flex: 1 0 100%;
  }
}

.verify-foot .verify-buttons > * {
  @media (width <= 760px) {
    flex: 1 1 auto;
    min-height: var(--os-ctl);
  }
}
</style>
