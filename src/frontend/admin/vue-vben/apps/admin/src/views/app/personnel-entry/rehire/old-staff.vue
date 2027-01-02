<script setup lang="ts">
// 缺档原号证明使用共用材料上传，核准前不能从本面板发单。
import type { Directory } from '../issue-schema';
import type { Issue, Old } from './rehire';

import type { VbenFormSchema } from '#/adapter/form';

import { computed, ref, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import {
  personnelFailure,
  personnelMessage,
  personnelPaging,
  usePersonnel,
} from '#/api';
import { PersonnelUpload } from '#/views/app/personnel/shared';

import OsCard from '../../../../components/os/os-card.vue';
import OsList from '../../../../components/os/os-list.vue';
import OsNotice from '../../../../components/os/os-notice.vue';
import OsRow from '../../../../components/os/os-row.vue';
import OsStatus from '../../../../components/os/os-status.vue';
import EntryFields from '../entry-fields.vue';
import { t } from '../intake/labels';
import WideFacts from '../proxy/wide-facts.vue';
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

// 上传依据前再列一遍原来的工作，门店写名称。
const recap = computed(() => {
  const { formerName, from, lastDay, note, number, store } = data.value;
  const shop = props.directory.stores?.find((item) => item.value === store);
  const values = {
    formerName,
    number,
    oldStore: shop?.label,
    from,
    lastDay,
    note,
  };
  return Object.entries(values).map(([key, value]) => ({
    key,
    label: t(key),
    value,
  }));
});

// 核对清单里先写原来的工作要点，没有返回的不编。
function former(row: Old) {
  return [
    [t('formerName'), row.formerName],
    [t('number'), row.number],
    [t('oldStore'), row.storeName],
    [t('from'), row.from],
  ].flatMap(([name, value]) => (value ? [`${name} ${value}`] : []));
}

// 退回要马上处理，核准用对勾，等别人核对只作说明。
const states = {
  PASS: { kind: 'good', text: 'passed' },
  PENDING: { kind: 'note', text: 'pendingOld' },
  RETURNED: { kind: 'bad', text: 'returned' },
} as const;
function status(row: Old) {
  return states[row.state as keyof typeof states];
}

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
  <OsCard :title="t('proofTitle')">
    <div class="old-staff">
      <p class="old-staff-note">{{ t('proofHint') }}</p>
      <OsNotice v-if="message" kind="bad">{{ message }}</OsNotice>
      <template v-if="issue">
        <EntryFields
          v-if="!send"
          ref="fields"
          :schema="schema"
          :values="data"
          @change="(values) => Object.assign(data, values)"
        />
        <!-- 内容锁定后先给要点，看清了再上传依据。 -->
        <section v-else>
          <h3>{{ $t('osEntry.rehire.again') }}</h3>
          <WideFacts :rows="recap" />
          <PersonnelUpload
            class="old-staff-upload"
            :send="send"
            :label="t('proof')"
            @uploaded="uploaded"
          />
        </section>
        <!-- 取消会清掉本次填写，不留给下一个人 -->
        <div class="old-staff-actions">
          <a-button @click="reset">{{ t('cancel') }}</a-button>
          <a-button v-if="!send" type="primary" @click="attach">
            {{ t('attach') }}
          </a-button>
        </div>
      </template>
      <template v-else>
        <!-- 先填原任职情况，也可以先看别人核对到哪一步 -->
        <div class="old-staff-actions">
          <a-button type="primary" @click="start()">
            {{ t('prepareProof') }}
          </a-button>
          <a-button :loading="busy" @click="progress(1)">
            {{ t('progress') }}
          </a-button>
        </div>
        <p v-if="rows?.length === 0" role="status" class="old-staff-note">
          {{ t('listEmpty') }}
        </p>
        <!-- 每条先写原来的工作，右边只放这一条能办的事。 -->
        <OsList v-else-if="rows" :label="$t('osEntry.rehire.list')">
          <OsRow v-for="item in rows" :key="item.revisionId">
            {{ item.name || $t('os.none') }}
            <template #meta>
              <span v-for="part in former(item)" :key="part">{{ part }}</span>
              <OsStatus v-if="status(item)" :kind="status(item).kind">
                {{ t(status(item).text) }}
              </OsStatus>
            </template>
            <!-- 核准的按原安排发起，退回的补证明，等核对的没有按钮 -->
            <template v-if="item.state === 'PASS'" #action>
              <a-popconfirm :title="t('sendOld')" @confirm="retrieve(item)">
                <a-button :loading="busy">{{ t('resumeOld') }}</a-button>
              </a-popconfirm>
            </template>
            <template v-else-if="item.state === 'RETURNED'" #action>
              <a-button :disabled="busy" @click="retrieve(item)">
                {{ t('supplement') }}
              </a-button>
            </template>
          </OsRow>
        </OsList>
        <!-- 超过一页才翻页 -->
        <div v-if="total > 20" class="old-staff-actions">
          <a-button :disabled="page === 1" @click="progress(page - 1)">
            {{ t('prev') }}
          </a-button>
          <a-button :disabled="page * 20 >= total" @click="progress(page + 1)">
            {{ t('next') }}
          </a-button>
        </div>
      </template>
    </div>
  </OsCard>
</template>
<style scoped>
/* 各块上下排开，间距一致 */
.old-staff {
  display: flex;
  flex-direction: column;
  gap: var(--os-s4);
  line-height: var(--os-lh);
}

.old-staff h3 {
  margin: 0 0 var(--os-s2);
  font-size: 16px;
  font-weight: var(--os-w-bold);
}

/* 说明用次要颜色 */
.old-staff-note {
  margin: 0;
  color: var(--os-ink-2);
}

.old-staff-upload {
  margin-top: var(--os-s3);
}

/* 按钮放不下就换行 */
.old-staff-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
}

/* 手机上按钮加高，动作换到要点下面，不挤窄文字。 */
.old-staff .ant-btn {
  @media (width <= 760px) {
    min-height: var(--os-ctl);
  }
}

.old-staff .os-row {
  @media (width <= 760px) {
    flex-wrap: wrap;
  }
}

.old-staff .os-row > :deep(.os-row-body) {
  @media (width <= 760px) {
    flex-basis: 100%;
  }
}
</style>
