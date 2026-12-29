<script setup lang="ts">
// 图35经办人录入、补缺项和退回重交。核对人沿用工作台独立面板。
import type { Option } from '#/views/app/personnel-entry/intake/transfer';

import { computed, onMounted, ref, shallowRef } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import {
  personnelFailure,
  personnelGuard,
  personnelMessage,
  usePersonnel,
} from '#/api';
import Chooser from '#/views/app/personnel-entry/intake/chooser.vue';
import { t } from '#/views/app/personnel-entry/intake/labels';
import SheetUpload from '#/views/app/personnel-entry/intake/sheet-upload.vue';
import SummaryCards from '#/views/app/personnel-entry/intake/summary-cards.vue';
import { intakeOptions } from '#/views/app/personnel-entry/intake/transfer';
import {
  downloadReport,
  workbook,
} from '#/views/app/personnel-entry/intake/workbook';
import { sendOnce } from '#/views/app/personnel-entry/session';

import { PersonnelState } from '../shared';
import { openingBatch } from './opening';
import Returned from './returned.vue';

const emit = defineEmits<{ close: [] }>();
const { roster, entry } = usePersonnel(clear);
const guard = personnelGuard(); // 切账后阻断后续逐人操作
const options = shallowRef<Option[]>([]); // 已核准模板
const choice = shallowRef<Option>(); // 当前受理门店
const status = ref<'empty' | 'failed' | 'loading' | 'ready'>('loading');
const busy = ref(false); // 防连点
const returned = ref(false); // 经办退回页
const selected = ref<string>(); // 本次打开的批次
const task = shallowRef<ReturnType<typeof openingBatch>>(); // 当前工作簿
const state = computed(() => task.value?.state);
const result = computed(() => state.value?.result);
const showName = computed(() =>
  result.value?.issues?.some((item) => item.name),
);
const remaining = computed(() => task.value?.remaining ?? 0);
const errorText = ref('');
const requestTemplate = sendOnce(roster.TemplateOpening);
const [Drawer, drawer] = useVbenDrawer({
  onBeforeClose: () => !busy.value,
  onOpenChange(open) {
    if (!open) clear();
  },
});

// 不在标签页外保留原档和预检结果。
function clear() {
  task.value = undefined;
  choice.value = undefined;
  selected.value = undefined;
  emit('close');
}

// 同步清场后不使用已失效的模板。
async function read() {
  status.value = 'loading';
  try {
    const data = await intakeOptions(entry, 'HISTORY');
    options.value = data.options;
    if (options.value.length === 1) choice.value = options.value[0];
    status.value = options.value.length ? 'ready' : 'empty';
  } catch (error) {
    status.value = 'failed';
    errorText.value = personnelMessage(error);
  }
}

// 每位员工只消费一份已确认预检，工作簿和手动输入不进入错误信息。
async function run(action: () => Promise<void>) {
  if (busy.value) return;
  busy.value = true;
  errorText.value = '';
  try {
    await action();
  } catch (error) {
    const code = personnelFailure(error);
    errorText.value =
      code === 400
        ? t('bad')
        : code === 409
          ? t('conflict')
          : personnelMessage(error);
    if (errorText.value) notification.error({ message: errorText.value });
  } finally {
    busy.value = false;
  }
}

// 新模板不预发入职登记号。
async function template() {
  if (!choice.value) return;
  const { objectId, templateKey } = choice.value;
  const result = await requestTemplate({ objectId, templateKey });
  downloadReport(result, t('opening'));
}

// 只接收原模板工作簿，不提供更新、覆盖或自动认人选项。
async function upload(file: File) {
  if (!choice.value) return;
  const content = await workbook(file);
  guard();
  task.value = openingBatch(roster, choice.value, content, guard);
  await task.value.preview();
}

// 返回退回批次时销毁详情的版本。
function back() {
  if (selected.value) selected.value = undefined;
  else returned.value = false;
}

// 改原表后必须创建新的预检操作。
function reset() {
  selected.value = undefined;
  returned.value = false;
  task.value = undefined;
  errorText.value = '';
}
onMounted(() => {
  drawer.open();
  void read();
});
</script>
<template>
  <Drawer :title="t('opening')" class="w-full max-w-[980px]">
    <PersonnelState
      :state="status"
      :message="errorText"
      :empty-text="t('none')"
      @retry="read"
    >
      <div :inert="busy">
        <Chooser
          v-model="choice"
          :options="options"
          :disabled="!!task || returned"
        />
        <Returned
          v-if="returned && choice"
          :key="selected ?? choice.objectId"
          :object-id="choice.objectId"
          :batch-key="selected"
          @back="back"
          @open="selected = $event"
          @correct="reset"
        />
        <template v-else-if="!result">
          <h3>{{ t('openIntro') }}</h3>
          <p>{{ t('openText') }}</p>
          <a-space class="my-3">
            <a-button :disabled="!choice" @click="run(template)">{{
              t('template')
            }}</a-button>
            <a-button
              type="link"
              :disabled="!choice"
              @click="returned = true"
              >{{ t('returnedList') }}</a-button
            >
          </a-space>
          <SheetUpload
            v-if="choice"
            @file="(file) => run(() => upload(file))"
          />
          <p class="mt-4">{{ t('openShared') }}</p>
          <p>{{ t('openFill') }}</p>
          <a-button v-if="task" @click="run(() => task!.preview())">{{
            t('read')
          }}</a-button>
        </template>
        <template v-else>
          <h3>{{ t('check') }}</h3>
          <SummaryCards
            opening
            :total="result.total ?? 0"
            :eligible="result.eligible ?? 0"
            :invalid="result.invalid ?? 0"
          />
          <table v-if="result.issues?.length" class="mb-4 w-full text-left">
            <thead class="bg-muted">
              <tr>
                <th>{{ t('row') }}</th>
                <th v-if="showName">{{ t('name') }}</th>
                <th>{{ t('problem') }}</th>
                <th>{{ t('fix') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(item, i) in result.issues" :key="i" class="border-b">
                <td>{{ t('rowNo', { n: item.row ?? '' }) }}</td>
                <td v-if="showName">{{ item.name }}</td>
                <td>{{ item.problem }}</td>
                <td>{{ item.fix }}</td>
              </tr>
            </tbody>
          </table>
          <div
            v-if="state?.sent"
            class="my-4 rounded bg-blue-50 p-4 text-blue-950"
            role="status"
          >
            {{ t('sentCount', { n: state.sent }) }}
          </div>
          <a-button v-if="!state?.unknown" @click="reset">{{
            t(remaining || result.invalid ? 'again' : 'openAgain')
          }}</a-button>
          <p v-if="state?.unknown" role="alert">{{ t('pending') }}</p>
        </template>
        <p class="text-muted-foreground mt-4">{{ t('openReview') }}</p>
        <p v-if="errorText" class="text-destructive" role="alert">
          {{ errorText }}
        </p>
      </div>
    </PersonnelState>
    <template #footer>
      <a-button :disabled="busy" @click="drawer.close()">{{
        t(state?.sent ? 'close' : 'cancel')
      }}</a-button>
      <a-button
        v-if="state?.conflict"
        type="primary"
        :loading="busy"
        @click="run(() => task!.preview())"
        >{{ t('read') }}</a-button
      >
      <a-button
        v-else-if="remaining"
        type="primary"
        :loading="busy"
        @click="run(() => task!.submit())"
      >
        {{
          state?.unknown
            ? t('query')
            : t(state?.sent ? 'resumeSend' : 'send', { n: remaining })
        }}
      </a-button>
    </template>
  </Drawer>
</template>
<style scoped>
td,
th {
  padding: 10px 8px;
}
</style>
