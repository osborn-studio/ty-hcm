<script setup lang="ts">
// 图 13～16 的单据核验、补交复核、审批与撤回。
import type { View } from './decision';

import { computed, onMounted, onScopeDispose, ref, watch } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { Alert as AAlert, Modal as AModal } from 'ant-design-vue';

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

import EntryAction from '../entry-action.vue';
import CheckOverview from './check-overview.vue';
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
    before: item.value,
    after: item.recognized,
  }));
}
const differences = computed(() => (view.value ? compare(view.value) : []));
const state = computed(() => {
  if (view.value) return 'ready';
  return ui.busy ? 'loading' : 'failed';
});
const canVerify = computed(() => ui.can('VERIFY') || ui.can('RETURN_FIELDS'));
const unconfirmed = computed(
  () =>
    view.value?.mode === 'PROXY' && view.value.confirmation === '本人未确认',
);
const isReturn = computed(() => ui.intent === 'RETURN');
const isWithdraw = computed(() => ui.intent === 'WITHDRAW');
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
    <PersonnelState :state="state" :message="ui.errors" @retry="open">
      <div v-if="view" class="flex flex-col gap-3">
        <header class="bg-card flex items-center gap-3 rounded-md p-3">
          <a-button type="link" @click="close">‹ {{ label('back') }}</a-button>
          <strong>{{ label('title') }}</strong>
          <PersonnelTag :value="view.stage" />
        </header>
        <PersonnelSteps :current="ui.can('WITHDRAW') ? 3 : 2" />
        <CheckOverview top :view="view" :busy="ui.blocked" />
        <AAlert v-if="ui.errors" show-icon type="error" :message="ui.errors" />
        <AAlert
          v-if="ui.pending"
          show-icon
          type="warning"
          :message="label('waiting')"
        />
        <a-button v-if="ui.pending" :loading="ui.busy" @click="ui.query">
          {{ label('query') }}
        </a-button>
        <section v-if="ui.conflict" class="bg-card rounded-md p-4">
          <AAlert show-icon type="warning" :message="label('reviewAgain')" />
          <PersonnelCompare conflict :rows="ui.differences" />
          <a-button class="mt-3" @click="ui.accept">
            {{ label('accept') }}
          </a-button>
        </section>
        <!-- 审批退回后公司不可在原单上调整。 -->
        <section
          v-if="view.stage === 'RETURNED'"
          class="bg-card rounded-md p-4"
        >
          <b>{{ label('returned') }}</b>
          <p>{{ view.approvalReason }}</p>
          <p>{{ label('returnedHint') }}</p>
          <a-button
            v-if="ui.can('CANCEL')"
            danger
            :disabled="ui.blocked"
            @click="extra = 'CANCEL'"
          >
            {{ label('cancelCase') }}
          </a-button>
        </section>
        <section v-if="view.dispute" class="bg-card rounded-md p-4">
          <template v-if="view.dispute === 'CHECK'">
            <strong>{{ label('dispute') }}</strong>
            <p>{{ view.disputed?.map((key) => field(key)).join(' · ') }}</p>
            <a-button :disabled="ui.blocked" @click="resolve(false)">
              {{ label('right') }}
            </a-button>
            <a-button :disabled="ui.blocked" @click="resolve(true)">
              {{ label('wrong') }}
            </a-button>
            <PersonnelReason
              ref="reason"
              :title="label('dispute')"
              :label="label('reason')"
              :consequence="label('resolve')"
              :save="(note) => ui.resolve(wrong, note)"
            />
          </template>
          <span v-else-if="['ACCEPT', 'REOPEN'].includes(view.dispute)">{{
            label(view.dispute)
          }}</span>
        </section>
        <AAlert
          v-if="ui.rows.issues"
          show-icon
          type="warning"
          :message="label('problem', { count: ui.rows.issues })"
        />
        <AAlert
          v-if="view.recognitionMessage"
          show-icon
          type="info"
          :message="label('manual')"
        />
        <!-- 原件随单据版本换页，上一版凭据不可再用于通过。 -->
        <section v-if="ui.photos.length > 0" class="bg-card rounded-md p-5">
          <h3 class="mb-4 font-semibold">
            {{ label(view.mode === 'PROXY' ? 'proxyPhotos' : 'photos') }}
            <small class="text-muted-foreground ml-2 font-normal">{{
              label('enlarge')
            }}</small>
          </h3>
          <div class="grid gap-4 md:grid-cols-3">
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
        </section>
        <ReviewRows
          :view="view"
          :draft="ui.draft"
          :seen="ui.seen"
          :busy="ui.blocked || !canVerify"
          @retry="ui.retry"
        />
        <details v-if="differences.length > 0" class="bg-card rounded-md p-4">
          <summary class="cursor-pointer">{{ label('compareTitle') }}</summary>
          <PersonnelCompare :rows="differences" />
        </details>
        <CheckOverview
          :view="view"
          :busy="ui.blocked"
          @action="action"
          @pause="extra = 'PAUSE'"
          @reload="open"
        />
        <footer
          class="bg-card sticky bottom-0 z-10 flex flex-wrap items-center gap-3 rounded-md p-4 shadow-sm"
        >
          <a-button
            v-if="canVerify"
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
            v-if="ui.can('RETURN_FIELDS')"
            danger
            :disabled="ui.blocked || !ui.summary.valid || !ui.summary.returns"
            @click="ui.request('RETURN')"
          >
            {{ label('sendBack', { count: ui.summary.returns }) }}
          </a-button>
          <a-button
            v-if="ui.can('SUBMIT')"
            type="primary"
            :disabled="ui.blocked || !ui.summary.submit || ui.check.blocked"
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
          <span v-if="ui.summary.returns" class="text-orange-600">{{
            label('blockedReturns', { count: ui.summary.returns })
          }}</span>
          <span v-if="ui.saving">{{ label('saving') }}</span>
        </footer>
        <!-- 退回和送审均须经办人再次确认。 -->
        <AModal
          :open="Boolean(ui.intent)"
          :title="title"
          :ok-text="okText"
          :cancel-text="
            label(unconfirmed && ui.intent === 'SUBMIT' ? 'wait' : 'cancel')
          "
          :ok-button-props="{ danger: isReturn }"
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
            <p v-if="unconfirmed" class="text-orange-600">
              {{ label('unconfirmed') }}
            </p>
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
