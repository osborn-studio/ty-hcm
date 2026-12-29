<script setup lang="ts">
// 缺档原号证明使用共用材料上传，核准前不能从本面板发单。
import type { Directory } from '../issue-schema';
import type { Issue, Old } from './rehire';

import type { VbenFormSchema } from '#/adapter/form';

import { computed, ref, shallowRef } from 'vue';

import { notification } from 'ant-design-vue';

import {
  personnelFailure,
  personnelMessage,
  personnelPaging,
  usePersonnel,
} from '#/api';
import { PersonnelUpload } from '#/views/app/personnel/shared';

import EntryFields from '../entry-fields.vue';
import { t } from '../intake/labels';
import { resumeProof } from './binding';
import { proofTransfer } from './rehire';
import { approvedIssue, formerPeriod, originalRequest } from './resume';

const props = defineProps<{
  directory: Directory;
  prepare: () => Promise<Issue | undefined>;
}>();
const emit = defineEmits<{ done: [id?: string]; lock: [value: boolean] }>();
const { entry } = usePersonnel();
const data = ref<Record<string, string>>({}); // 原任职信息
const issue = shallowRef<Issue>(); // 经核对的本次安排
const previous = ref<string>(); // 退补来源
const fields = ref<InstanceType<typeof EntryFields>>();
const send = shallowRef<ReturnType<typeof proofTransfer>>(); // 唯一证明
const rows = shallowRef<Old[]>(); // 本人经办页
const page = ref(1); // 页码
const total = ref(0); // 核对单总数
const busy = ref(false);
const message = ref('');
const dates = { valueFormat: 'YYYY-MM-DD' }; // 公司业务日
// 同一套必填规则，日期输出公司日历值。
function field(
  fieldName: string,
  component: VbenFormSchema['component'],
  componentProps: Record<string, unknown> = {},
  key = fieldName,
): VbenFormSchema {
  return {
    fieldName,
    component,
    label: t(key),
    rules: component === 'Select' ? 'selectRequired' : 'required',
    componentProps,
  };
}
const schema = computed<VbenFormSchema[]>(() => {
  const company = issue.value?.terms?.company;
  const options = props.directory.stores?.filter(
    (item) => item.company === company,
  );
  return [
    field('formerName', 'Input'),
    field('number', 'Input'),
    field('store', 'Select', { options }, 'oldStore'),
    field('from', 'DatePicker', dates),
    field('lastDay', 'DatePicker', dates),
    field('note', 'Textarea', { maxlength: 500 }),
  ];
});

// 切换前清除已绑定的证明和表单，不跨员工复制。
function reset() {
  previous.value = undefined;
  issue.value = undefined;
  data.value = {};
  send.value = undefined;
  message.value = '';
  emit('lock', false);
}

// 先用同一套发起校验，退补必须沿用原登记。
async function start(row?: Old) {
  const current = row
    ? row.issue && originalRequest(row.issue)
    : await props.prepare();
  if (!current) return;
  reset();
  rows.value = undefined;
  previous.value = row?.revisionId;
  issue.value = current;
  emit('lock', true);
}

// 只取本次表单的原任职字段，起止日期与新安排核对。
function previousJob(start = '') {
  const {
    store,
    formerName,
    number,
    note,
    from = '',
    lastDay = '',
  } = data.value;
  const period = formerPeriod(from, lastDay, start);
  if (!period) return;
  return {
    ...period,
    store,
    formerName,
    number,
    note,
    previousId: previous.value,
  };
}

// 表单校验后锁定姓名、经历和工号。
async function attach() {
  if (!issue.value) return;
  const result = await fields.value?.validate();
  // 异步校验期间可能已撤销当前办理。
  if (!result?.valid || !issue.value) return;
  const job = previousJob(issue.value.terms?.start);
  if (!job) {
    message.value = t('oldDates');
    return;
  }
  message.value = '';
  send.value = proofTransfer(entry, issue.value, job);
}

// 无敏感资料的安全提示。
function failed(error: unknown) {
  message.value =
    personnelFailure(error) === 409 ? t('oldChanged') : personnelMessage(error);
}

// 只查当前经办的核对进度。
async function progress(next: number) {
  if (busy.value) return;
  busy.value = true;
  message.value = '';
  try {
    const result = await entry.ListOldStaff({
      ...personnelPaging({ page: next, pageSize: 20 }),
      mine: true,
    });
    page.value = next;
    total.value = Number(result.total ?? 0);
    rows.value = result.items ?? [];
  } catch (error) {
    failed(error);
  } finally {
    busy.value = false;
  }
}

// 原件成功归单才进入待核对。
function uploaded(value: unknown) {
  const row = value as Old;
  if (row.state !== 'PENDING' || !row.revisionId) {
    message.value = t('oldChanged');
    return;
  }
  notification.success({ message: t('sentOld') });
  reset();
  void progress(1);
}

// 经办原稿逐次重读，不在列表缓存登录名或工资。
async function retrieve(row: Old) {
  if (busy.value) return;
  busy.value = true;
  try {
    const fresh = await resumeProof(entry.ViewOldStaff, row);
    if (row.state === 'RETURNED') await start(fresh);
    else if (approvedIssue(fresh)) await complete(fresh);
    else message.value = t('oldChanged');
  } catch (error) {
    failed(error);
  } finally {
    busy.value = false;
  }
}

// 以原申请和请求号发单，系统仍会核验本人、原公司和号码。
async function complete(row: Old) {
  const body = approvedIssue(row);
  if (!body) return;
  busy.value = true;
  try {
    const result = await entry.IssuePersonnelEntry(originalRequest(body));
    notification.success({ message: t('posted') });
    emit('done', body.mode === 'PROXY' ? result.caseId : undefined);
  } catch (error) {
    failed(error);
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <a-card :title="t('proofTitle')">
    <p>{{ t('proofHint') }}</p>
    <p v-if="message" class="text-destructive" role="alert">{{ message }}</p>
    <template v-if="issue">
      <div :inert="!!send">
        <EntryFields
          ref="fields"
          :schema="schema"
          :values="data"
          @change="(values) => Object.assign(data, values)"
        />
      </div>
      <PersonnelUpload
        v-if="send"
        :send="send"
        :label="t('proof')"
        @uploaded="uploaded"
      />
      <a-space>
        <a-button @click="reset">{{ t('cancel') }}</a-button>
        <a-button v-if="!send" type="primary" @click="attach">
          {{ t('attach') }}
        </a-button>
      </a-space>
    </template>
    <template v-else>
      <a-space>
        <a-button @click="start()">{{ t('prepareProof') }}</a-button>
        <a-button :loading="busy" @click="progress(1)">
          {{ t('progress') }}
        </a-button>
      </a-space>
      <p v-if="rows?.length === 0">{{ t('listEmpty') }}</p>
      <div
        v-for="item in rows"
        :key="item.revisionId"
        class="flex items-center gap-4 border-b py-3"
      >
        <strong>{{ item.name }}</strong>
        <span>{{ item.formerName }} {{ item.number }}</span>
        <a-tag v-if="item.state === 'PENDING'">{{ t('pendingOld') }}</a-tag>
        <template v-if="item.state === 'PASS'">
          <a-tag color="green">{{ t('passed') }}</a-tag>
          <a-popconfirm :title="t('sendOld')" @confirm="retrieve(item)">
            <a-button :loading="busy">{{ t('resumeOld') }}</a-button>
          </a-popconfirm>
        </template>
        <template v-if="item.state === 'RETURNED'">
          <a-tag color="orange">{{ t('returned') }}</a-tag>
          <a-button :disabled="busy" @click="retrieve(item)">
            {{ t('supplement') }}
          </a-button>
        </template>
      </div>
      <a-space v-if="total > 20">
        <a-button :disabled="page === 1" @click="progress(page - 1)">
          {{ t('prev') }}
        </a-button>
        <a-button :disabled="page * 20 >= total" @click="progress(page + 1)">
          {{ t('next') }}
        </a-button>
      </a-space>
    </template>
  </a-card>
</template>
