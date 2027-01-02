<script setup lang="ts">
// 图19、20整批办理仅在当前抽屉保存，请求回执和登记号不进入网址。
import type { Batch, Option } from './transfer';

import { computed, onMounted, ref, shallowRef } from 'vue';

import { useVbenDrawer, useVbenModal } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  personnelFailure,
  personnelGuard,
  personnelMessage,
  personnelPaging,
  usePersonnel,
} from '#/api';
import { PersonnelState, PersonnelSteps } from '#/views/app/personnel/shared';

import OsList from '../../../../components/os/os-list.vue';
import OsNotice from '../../../../components/os/os-notice.vue';
import OsRow from '../../../../components/os/os-row.vue';
import { sendOnce } from '../session';
import CheckResult from './check-result.vue';
import Chooser from './chooser.vue';
import { batchTime } from './clock';
import { t } from './labels';
import { splitLines } from './selection';
import SheetUpload from './sheet-upload.vue';
import { createBatch, expired, intakeOptions } from './transfer';
import { downloadReport } from './workbook';

const emit = defineEmits<{ close: []; done: []; waiting: [] }>();
const { approval, entry } = usePersonnel(() => emit('close'));
const guard = personnelGuard(); // 开窗以来的权限代次
const zone = ref<string>(); // 受理账套的时区
const options = shallowRef<Option[]>([]); // 已核准的门店
const choice = shallowRef<Option>(); // 当前受理对象
const resumes = shallowRef<Batch[]>([]); // 可继续办理的原件
const task = shallowRef<ReturnType<typeof createBatch>>(); // 最新批次
const state = computed(() => task.value?.state);
const result = computed(() => state.value?.result);
const groups = computed(() => splitLines(result.value?.lines));
const file = shallowRef<File>(); // 只在传输中保留
const step = ref(0); // 当前步骤
const busy = ref(false); // 防止连点
const conflict = ref(false); // 需重查
const message = ref(''); // 业务错误
const loading = ref<'empty' | 'failed' | 'loading' | 'ready'>('loading');
// 下载模板和上传都算选文件，界面上只说三步。
const steps = computed(() =>
  ['stepPick', 'stepCheck', 'stepConfirm'].map((key) =>
    $t(`osEntry.intake.${key}`),
  ),
);
const stage = computed(() => Math.max(step.value - 1, 0));
// 有结果、没过期、没变化时才有人可以导入。
const importable = computed(
  () =>
    step.value === 2 &&
    groups.value.ready.length > 0 &&
    !conflict.value &&
    !expired(state.value?.deadline) &&
    !!result.value?.snapshot,
);
const requestTemplate = sendOnce(entry.TemplateIntake);
const [Form, form] = useVbenForm({
  layout: 'vertical',
  showDefaultActions: false,
  wrapperClass: 'grid-cols-1',
  schema: [
    {
      component: 'InputNumber',
      fieldName: 'count',
      label: t('count'),
      rules: 'required',
      defaultValue: 1,
      componentProps: { min: 1, max: 10_000, precision: 0 },
    },
  ],
});
const [Drawer, drawer] = useVbenDrawer({
  onBeforeClose: () => !busy.value,
  onOpenChange(open) {
    if (!open) finish(false);
  },
});
const [Confirm, confirm] = useVbenModal({
  onConfirm: submit,
  onCancel: () => {
    step.value = 2;
    confirm.close();
  },
});
const [Invalid, invalid] = useVbenModal(); // 文件不合格只允许另选原件
const rejected = ref(''); // 本次未受理原因
const [Success, success] = useVbenModal({
  onOpenChange(open) {
    if (!open) finish(false);
  },
});

// 关闭已办批次时刷新员工入职。
function finish(waiting: boolean) {
  if (waiting) emit('waiting');
  else if (state.value?.confirmed) emit('done');
  else emit('close');
}

// 模板不带时区。工作台不可用时保留上传入口并明确标注统一时标。
async function readZone() {
  const query = { tab: 'mine', ...personnelPaging({ page: 1, pageSize: 1 }) };
  const desk = await approval
    .PersonnelApprovalDesk(query)
    .catch(() => undefined);
  zone.value = desk?.zone;
}

// 与工作台授权同步，失败后保留已选门店和已填人数。
async function read() {
  loading.value = 'loading';
  try {
    const [data] = await Promise.all([
      intakeOptions(entry, 'ENTRY'),
      readZone(),
    ]);
    guard();
    options.value = data.options;
    resumes.value = data.batches.filter(
      (b) => b.requestId && !expired(b.deadline),
    );
    if (options.value.length === 1) choice.value = options.value[0];
    loading.value = options.value.length > 0 ? 'ready' : 'empty';
  } catch (error) {
    message.value = personnelMessage(error, 'failed');
    loading.value = 'failed';
  }
}

// 错误信息仅使用本地安全字典。
function reportError(error: unknown) {
  const code = personnelFailure(error);
  // 文件格式或大小无法通过检查时释放原件，网络中断仍允许续传。
  if (file.value && (code === 400 || code === 413)) {
    changeFile();
    rejected.value = code === 400 ? t('correctFile') : personnelMessage(error);
    invalid.open();
    return;
  }
  conflict.value = code === 409;
  message.value = code === 400 ? t('bad') : personnelMessage(error);
  if (message.value) notification.error({ message: message.value });
}

// 串行执行同一批次的操作。
async function run(action: () => Promise<void>) {
  if (busy.value) return;
  busy.value = true;
  message.value = '';
  try {
    await action();
  } catch (error) {
    reportError(error);
  } finally {
    busy.value = false;
  }
}

// 预发登记只能由实际模板生成。
async function template() {
  const scope = choice.value;
  if (!scope) return;
  const { valid } = await form.validate();
  if (!valid) return;
  const { objectId, templateKey } = scope;
  const { count } = await form.getValues();
  const reply = await requestTemplate({ objectId, templateKey, count });
  downloadReport(reply, t('file'));
  changeFile();
}

// 更换文件只在点击重新上传后进行。
function changeFile() {
  step.value = 1;
  task.value = undefined;
  conflict.value = false;
  file.value = undefined;
  message.value = '';
}

// 新文件使用独立请求，续传只使用原任务。
async function upload(value: File) {
  if (!choice.value) return;
  if (file.value !== value)
    task.value = createBatch(entry, choice.value, {}, guard);
  file.value = value;
  await task.value!.upload(value);
  file.value = undefined;
  checked();
}

// 回到未完成文件，只重查不重新创建。
async function resume(batch: Batch) {
  const scope = options.value.find(
    (item) =>
      item.objectId === batch.objectId &&
      item.templateKey === batch.templateKey,
  );
  if (!scope) return;
  choice.value = scope;
  task.value = createBatch(entry, scope, batch, guard);
  await refresh();
}

// 先展现新结果再允许重新确认。
async function refresh() {
  await task.value?.preview();
  checked();
}

// 不可解析的文件也可以下载服务器提供的清单。
function checked() {
  conflict.value = false;
  step.value = 2;
  if (result.value?.state === 'FAILED') message.value = t('bad');
}

// 确认后结果未知只可查证。
function submit() {
  confirm.close();
  step.value = 2;
  void run(async () => {
    await task.value?.submit();
    if (
      !state.value?.unknown &&
      state.value?.confirmed &&
      result.value?.snapshot
    )
      success.open();
  });
}

// 确认前停在第三步，返回修改时回到检查结果。
function ask() {
  step.value = 3;
  confirm.open();
}

// 调用原批次返回的安全清单。
async function report() {
  if (result.value) downloadReport(result.value, t('report'));
}
onMounted(() => {
  drawer.open();
  void read();
});
</script>
<template>
  <Drawer class="w-full max-w-[840px]" :title="t('title')">
    <PersonnelState
      :state="loading"
      :message="message"
      :empty-text="t('none')"
      @retry="read"
    >
      <div class="intake" :inert="busy">
        <PersonnelSteps :current="stage" :steps="steps" />
        <Chooser v-model="choice" :options="options" :disabled="step !== 0" />
        <!-- 没办完的名单放在最前，接着办不用重新上传。 -->
        <template v-if="step === 0">
          <section v-if="resumes.length > 0">
            <h3>{{ $t('osEntry.intake.unfinished') }}</h3>
            <OsList :label="$t('osEntry.intake.unfinished')">
              <OsRow v-for="batch in resumes" :key="batch.requestId">
                {{ t('file') }}
                <template #meta>
                  {{ t('expires', { date: batchTime(batch.deadline, zone) }) }}
                </template>
                <template #action>
                  <a-button type="link" @click="run(() => resume(batch))">
                    {{ t('resume') }}
                  </a-button>
                </template>
              </OsRow>
            </OsList>
          </section>
          <!-- 模板怎么填先说清，再填人数下载 -->
          <section>
            <h3>{{ t('intro') }}</h3>
            <ul class="intake-rules">
              <li>{{ t('required') }}</li>
              <li>{{ t('login') }}</li>
            </ul>
          </section>
          <Form />
          <!-- 下载模板是主按钮，已经有模板的直接上传 -->
          <div class="intake-actions">
            <a-button type="primary" :disabled="!choice" @click="run(template)">
              {{ t('template') }}
            </a-button>
            <a-button :disabled="!choice" @click="changeFile">
              {{ t('other') }}
            </a-button>
          </div>
          <p class="intake-note">{{ t('notice') }}</p>
        </template>
        <template v-else>
          <!-- 文件什么时候上传、什么时候到期，一直看得到。 -->
          <div class="intake-file">
            <span v-if="state?.firstAt">
              {{ t('file') }} ·
              {{ t('firstAt', { date: batchTime(state.firstAt, zone) }) }}
            </span>
            <a-button
              v-if="step === 2 && !state?.unknown"
              type="link"
              @click="changeFile"
            >
              {{ t('again') }}
            </a-button>
            <p class="intake-note">
              {{
                state?.deadline
                  ? t('expires', { date: batchTime(state.deadline, zone) })
                  : t('deadlineRule')
              }}
            </p>
          </div>
          <!-- 上传中断可以接着传，也能回去下载模板 -->
          <template v-if="step === 1">
            <SheetUpload @file="(value) => run(() => upload(value))" />
            <div class="intake-actions">
              <a-button v-if="file" @click="run(() => upload(file!))">
                {{ t('retry') }}
              </a-button>
              <a-button type="link" @click="step = 0">
                {{ t('template') }}
              </a-button>
            </div>
          </template>
          <OsNotice v-else-if="state?.unknown">{{ t('pending') }}</OsNotice>
          <OsNotice v-else-if="expired(state?.deadline)" kind="bad">
            {{ t('expired') }}
          </OsNotice>
          <OsNotice v-else-if="conflict">
            {{ t('changed') }}
            <template #action>
              <a-button @click="run(refresh)">{{ t('read') }}</a-button>
            </template>
          </OsNotice>
          <!-- 能导入几人、不能导入几人和原因 -->
          <CheckResult
            v-else-if="result"
            :result="result"
            @report="run(report)"
            @verify="(id) => run(() => task!.verify(id))"
          />
        </template>
        <OsNotice v-if="message" kind="bad">{{ message }}</OsNotice>
      </div>
      <!-- 上传和检查要等一会儿，读屏也要听得到。 -->
      <p role="status" class="intake-busy">
        {{ busy ? $t('osEntry.intake.working') : '' }}
      </p>
    </PersonnelState>
    <template #footer>
      <!-- 结果没查清时只能查，不能再导一次 -->
      <div class="intake-footer">
        <a-button :disabled="busy" @click="drawer.close()">
          {{ t('cancel') }}
        </a-button>
        <a-button
          v-if="state?.unknown"
          type="primary"
          :loading="busy"
          @click="submit"
        >
          {{ t('query') }}
        </a-button>
        <a-button
          v-else-if="importable"
          type="primary"
          :loading="busy"
          @click="ask"
        >
          {{
            groups.problems.length > 0
              ? t('first', { n: groups.ready.length })
              : t('confirm')
          }}
        </a-button>
      </div>
    </template>
    <Confirm
      :title="t('question', { n: groups.ready.length })"
      :confirm-text="t('accept')"
    >
      <!-- 导入几人、跳过几人、什么时候到期，确认前一次说完。 -->
      <div class="intake-words">
        <p>{{ t('explain', { n: groups.ready.length }) }}</p>
        <p v-if="groups.problems.length > 0">
          {{ t('skip', { n: groups.problems.length }) }}
        </p>
        <p v-if="state?.deadline">
          {{ t('expires', { date: batchTime(state.deadline, zone) }) }}
        </p>
      </div>
    </Confirm>
    <!-- 文件不合格时说明没有导入任何人 -->
    <Invalid :title="t('rejected')">
      <div class="intake-words">
        <p>{{ rejected }}</p>
        <p>{{ t('notImported') }}</p>
      </div>
      <template #footer>
        <div class="intake-footer">
          <a-button
            @click="
              step = 0;
              invalid.close();
            "
          >
            {{ t('template') }}
          </a-button>
          <a-button type="primary" @click="invalid.close()">
            {{ t('again') }}
          </a-button>
        </div>
      </template>
    </Invalid>
    <!-- 导入后直接去看等员工填写的单子 -->
    <Success :title="t('success', { n: state?.confirmed ?? 0 })">
      <div class="intake-words">
        <p>{{ t('sent') }}</p>
        <p v-if="groups.ready.some((line) => line.shortage)">
          {{ t('shortage') }}
        </p>
      </div>
      <template #footer>
        <div class="intake-footer">
          <a-button @click="finish(false)">{{ t('close') }}</a-button>
          <a-button type="primary" @click="finish(true)">
            {{ t('waiting') }}
          </a-button>
        </div>
      </template>
    </Success>
  </Drawer>
</template>
<style scoped>
/* 各块上下排开，间距一致 */
.intake {
  display: flex;
  flex-direction: column;
  gap: var(--os-s4);
  min-width: 0;
  padding: 0 var(--os-s1);
  line-height: var(--os-lh);
}

.intake h3 {
  margin: 0 0 var(--os-s2);
  font-size: 16px;
  font-weight: var(--os-w-bold);
}

/* 填写要求逐条列出 */
.intake-rules {
  padding-left: 1.2em;
  margin: 0;
  list-style: disc;
}

.intake-rules li + li {
  margin-top: var(--os-s2);
}

/* 补充说明用次要颜色 */
.intake-note {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

/* 说明占整行，重新上传跟在上传时间后面。 */
.intake-file {
  display: flex;
  flex-wrap: wrap;
  gap: 0 var(--os-s2);
  align-items: center;
}

.intake-file p {
  flex-basis: 100%;
}

.intake-actions,
/* 底部按钮靠右 */
.intake-footer {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
}

.intake-footer {
  justify-content: flex-end;
  width: 100%;
}

/* 手机上按钮加高并撑满，放不下就换行。 */
.intake-actions > *,
.intake-footer > *,
.intake-file > .ant-btn {
  @media (width <= 760px) {
    min-height: var(--os-ctl);
  }
}

.intake-actions > *,
.intake-footer > * {
  @media (width <= 760px) {
    flex: 1 1 auto;
  }
}

/* 处理中的提示不占固定位置 */
.intake-busy {
  margin: var(--os-s2) var(--os-s1) 0;
  color: var(--os-ink-2);
}

.intake-words {
  line-height: var(--os-lh);
}

.intake-words p {
  margin: 0;
}

.intake-words p + p {
  margin-top: var(--os-s2);
}
</style>
