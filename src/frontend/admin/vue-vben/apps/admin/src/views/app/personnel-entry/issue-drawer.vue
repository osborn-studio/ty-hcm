<script setup lang="ts">
import type { Field, Values } from './issue';
// 图 11、12 的发起、修改和冲突处理。抽屉关闭后销毁本次编辑状态。
import type { Directory } from './issue-schema';
import type { EntryRow } from './list';
import type { Former } from './rehire/binding';

import { computed, onMounted, ref, watch } from 'vue';

import { useVbenDrawer, useVbenModal } from '@vben/common-ui';
import { $t } from '@vben/locales';

import {
  PersonnelCompare,
  PersonnelState,
  PersonnelSteps,
  PersonnelTag,
} from '#/views/app/personnel/shared';

import OsCard from '../../../components/os/os-card.vue';
import OsNotice from '../../../components/os/os-notice.vue';
import OsStatus from '../../../components/os/os-status.vue';
import { useSeen } from '../../../components/os/seen';
import EntryFields from './entry-fields.vue';
import { t } from './intake/labels';
import { hasShortage } from './issue';
import {
  accountFields,
  jobFields,
  managerFields,
  payFields,
} from './issue-schema';
import { label } from './presentation';
import WideFacts from './proxy/wide-facts.vue';
import OldStaff from './rehire/old-staff.vue';
import FormerProfile from './rehire/profile.vue';
import { priorIssue } from './rehire/rehire';
import { managerChoices } from './scopes';
import { useIssue } from './use-issue';

const props = defineProps<{
  directory: Directory; // 当前获权候选
  edit: boolean; // 修改已发单的安排
  former?: Former; // 一次性原档
  row: EntryRow; // 列表当前行
}>();
const emit = defineEmits<{
  close: [];
  done: [caseId?: string];
  view: [caseId: string];
}>();
const checkingOld = ref(false); // 独立原号流程不允许直接发单
const frozen = ref(false); // 已有原安排时暂时锁定
const form = useIssue(props, (id) => emit('done', id));
const {
  values,
  post,
  groups,
  posts,
  target,
  state,
  errors,
  notice,
  login,
  dirty,
  checking,
  busy,
  conflict,
} = form;
// 输入改变前后的候选均来自按日查岗。
const options = computed(() => ({
  ...props.directory,
  ...form.scopes.value,
  allowed: form.allowed.value,
  managers: managerChoices(post.value?.managers),
  values: values.value,
  post: post.value,
  groups: groups.value,
  posts: posts.value,
  saved: !!target.value,
  locked: props.edit,
}));
const identity = computed(() =>
  props.edit ? [] : accountFields(options.value),
);
const job = computed(() => jobFields(options.value));
const manager = computed(() => managerFields(options.value));
const pay = computed(() => payFields(options.value));
const title = computed(() =>
  form.rehire.value ? t('rehire') : label(props.edit ? 'EDIT_JOB' : 'issue'),
);
const fields = ref<InstanceType<typeof EntryFields>[]>([]); // 实际显示的分区
const sections = computed(() =>
  [
    { name: 'newCase', schema: identity.value },
    { name: 'job', schema: job.value },
    { name: 'pay', schema: pay.value },
  ].filter((section) => section.schema.length),
);
// 只用正在显示的名称，不把内部键写给人看。
const place = computed(() => ({
  store:
    options.value.stores?.find((item) => item.value === values.value.store)
      ?.label ?? '',
  position: post.value?.positionName ?? '',
}));
// 按正在显示的公司、门店、岗位名称说明操作对象。
const summary = computed(() =>
  label('summary', { ...place.value, start: values.value.start ?? '' }),
);
// 修改安排时姓名不在表单里，取单据上的姓名。
const person = computed(() => values.value.name || props.row.employeeName);
// 填到哪写到哪，没填的不占位。
const headline = computed(() => {
  const { store, position } = place.value;
  const { start } = values.value;
  return [
    [store, position].filter(Boolean).join(' · '),
    start ? $t('osEntry.panel.arrive', { day: start }) : '',
  ].filter(Boolean);
});
// 选岗后接口带回的归属，没有返回的不列，也不让人重填。
const carried = computed(() => {
  const { organizationPath, departmentName, worksiteName } = post.value ?? {};
  return [
    { key: 'department', value: departmentName },
    { key: 'worksite', value: worksiteName },
    { key: 'organization', value: organizationPath },
  ].flatMap((item) =>
    item.value ? [{ ...item, label: label(item.key) }] : [],
  );
});
// 上级由岗位唯一带出时说明来源，改选后不再提示。
const suggested = computed(
  () =>
    !!post.value?.supervisor &&
    !post.value.chooseSupervisor &&
    values.value.supervisor === post.value.supervisor,
);
// 编制数只有三项都返回时才写。
const capacity = computed(() => {
  const { limit, used, held } = post.value ?? {};
  if (limit === undefined || used === undefined || held === undefined) return;
  return label('capacity', { limit, used, held });
});
// 账号核对结果：不能用的报错，还没核对的只作说明，其余可以办理。
const account = computed(() => {
  const result = login.value || 'noAccount';
  const kinds: Record<string, 'bad' | 'good' | 'note' | 'warn'> = {
    checkFirst: 'warn',
    disabled: 'bad',
    noAccount: 'note',
    taken: 'bad',
  };
  const shared = ['create', 'restore', 'reuse'].includes(result);
  return {
    kind: kinds[result] ?? 'good',
    text: shared ? t(result) : label(result),
  };
});
// 冲突、核实原工号和没有可填项时不能提交，底部不留空条。
const ready = computed(
  () => !checkingOld.value && !conflict.value && form.allowed.value.length > 0,
);
const proxy = computed(() => values.value.mode === 'PROXY');
const [Confirm, confirm] = useVbenModal({ onConfirm: submit });
const [Discard, discard] = useVbenModal({ onConfirm: () => emit('close') });
const [Drawer, drawer] = useVbenDrawer({
  onBeforeClose() {
    if (busy.value || checking.value) return false;
    if (dirty.value) discard.open();
    return !dirty.value;
  },
  onOpenChange(open) {
    if (!open) emit('close');
  },
});

// 校验失败按分区定位。
function locate(key: Field) {
  const el = document.querySelector<HTMLElement>(`#entry-${key}`);
  el?.scrollIntoView({ block: 'center' });
  // 单选组本身不能聚焦，落到第一个选项上。
  const input = el?.matches('input, textarea')
    ? el
    : el?.querySelector('input');
  (input ?? el)?.focus();
}

const failureNote = useSeen(notice); // 没办成的原因，出现时滚到眼前
// 对照表在最下面，出现时滚到眼前，免得以为没有反应。
const compared = ref<InstanceType<typeof OsCard>>(); // 两人同时改时的对照
watch(compared, (card) => {
  const el = card?.$el as HTMLElement | undefined;
  el?.scrollIntoView({ block: 'center' });
  el?.focus({ preventScroll: true });
});

// 手动保存与账号核对都在防抖计时结束前同步全部输入。
async function flush(save: boolean) {
  await Promise.all(fields.value.map((section) => section.flush()));
  await (save ? form.save(true) : form.checkLogin());
}

// 缺档员工由同一发起表单核验后送核原号，禁止另行手填新号。
async function original() {
  const valid = await Promise.all(
    fields.value.map((section) => section.validate()),
  );
  if (!valid.every((item) => item.valid) || !(await form.prepare())) return;
  const pairs = Object.entries(values.value).filter(([key]) =>
    form.allowed.value.includes(key),
  );
  return priorIssue(
    Object.fromEntries(pairs),
    form.registration.value || undefined,
  );
}

// 正式发起先校验再提示本人安排，保存草稿不强求填全。
async function prepare() {
  const valid = await Promise.all(
    fields.value.map((section) => section.validate()),
  );
  if ((await form.prepare()) && valid.every((result) => result.valid))
    confirm.open();
}

// 二次确认后才实际办理。
async function submit() {
  confirm.close();
  await form.save(false);
}

// 每个内置控件都转交给同一份页面草稿。
function change(changes: Values) {
  form.change(changes);
}

onMounted(() => {
  drawer.open();
  void form.read();
});
</script>

<template>
  <Drawer
    :title="title"
    class="w-full max-w-[1320px]"
    content-class="bg-background p-4"
    :footer="false"
  >
    <PersonnelState :state="state" @retry="form.read">
      <div class="issue">
        <!-- 标题已经在抽屉顶上，这里只写谁、哪个岗位、哪天到岗。 -->
        <section class="issue-head">
          <a-button type="link" @click="drawer.close()">
            ‹ {{ former ? t('back') : label('back') }}
          </a-button>
          <strong v-if="person">{{ person }}</strong>
          <span v-for="part in headline" :key="part">{{ part }}</span>
          <PersonnelTag :value="row.progress ?? 'DRAFT'" />
          <!-- 缺档员工先核实原工号，核实期间不能另发新单。 -->
          <a-button
            v-if="
              !former &&
              !edit &&
              !target &&
              !row.draftTarget &&
              !frozen &&
              form.allowed.value.includes('login')
            "
            class="issue-old"
            :disabled="busy || checking"
            @click="checkingOld = !checkingOld"
          >
            {{ t(checkingOld ? 'returnNew' : 'proofTitle') }}
          </a-button>
        </section>
        <!-- 改安排的单已经走到后面几步，不再标成刚发起。 -->
        <PersonnelSteps v-if="!edit" :current="0" />
        <FormerProfile v-if="former" :former="former" />
        <!-- 顶部问题摘要，点击直达对应控件。 -->
        <OsNotice v-if="errors.length > 0" kind="bad">
          <strong>{{ label('missing', { count: errors.length }) }}</strong>
          <ul class="issue-errors">
            <li v-for="field in errors" :key="field">
              <a-button size="small" @click="locate(field)">
                {{ label(field === 'position' ? 'post' : field) }}
              </a-button>
              <span>{{ form.problem(field) }}</span>
            </li>
          </ul>
        </OsNotice>
        <OsNotice v-if="edit">{{ label('companyLocked') }}</OsNotice>
        <OsNotice v-if="form.allowed.value.length === 0" kind="warn">
          {{ $t('osEntry.panel.denied') }}
        </OsNotice>
        <fieldset
          :disabled="busy || checking || !!conflict"
          class="issue-form"
          :inert="busy || checking || !!conflict || frozen"
        >
          <OsCard
            v-for="section in sections"
            :key="section.name"
            :title="label(section.name)"
          >
            <p v-if="section.name === 'job'" class="issue-hint">
              {{ label('jobHint') }}
            </p>
            <EntryFields
              ref="fields"
              :schema="section.schema"
              :values="values"
              @change="change"
            />
            <!-- 新建时核对本人账号。 -->
            <div
              v-if="
                section.name === 'newCase' &&
                form.allowed.value.includes('login') &&
                form.allowed.value.includes('name')
              "
              class="issue-account"
            >
              <a-button @click="flush(false)">
                {{ label('checkLogin') }}
              </a-button>
              <OsNotice class="issue-result" :kind="account.kind">
                {{ account.text }}
              </OsNotice>
              <a-checkbox
                v-if="login === 'existing'"
                :checked="form.selectedAccount.value"
                @update:checked="form.selectAccount"
              >
                {{ label('useAccount', { login: values.login ?? '' }) }}
              </a-checkbox>
            </div>
            <!-- 岗位带出的内容只看不填，上级可以改选。 -->
            <section
              v-if="section.name === 'job' && post"
              class="issue-carried"
            >
              <h3>{{ label('automatic') }}</h3>
              <WideFacts v-if="carried.length > 0" :rows="carried" />
              <EntryFields
                ref="fields"
                v-if="manager.length > 0"
                :schema="manager"
                :values="values"
                @change="change"
              />
              <p v-if="suggested" class="issue-hint">
                {{ $t('osEntry.panel.boss') }}
              </p>
              <!-- 编制只作提示，审批时由系统复核。 -->
              <div v-if="post.free !== undefined" class="issue-seats">
                <span>{{ label('balance') }}</span>
                <OsStatus :kind="post.free > 0 ? 'good' : 'warn'">
                  {{ label('free', { free: post.free }) }}
                </OsStatus>
                <span v-if="capacity" class="issue-hint">{{ capacity }}</span>
              </div>
              <OsNotice v-if="hasShortage(values, post)" kind="warn">
                {{ label('shortage') }}
              </OsNotice>
            </section>
          </OsCard>
          <OsNotice v-if="!edit">
            {{ label(proxy ? 'proxyHint' : 'notice') }}
          </OsNotice>
        </fieldset>
        <OldStaff
          v-if="checkingOld"
          :directory="options"
          :prepare="original"
          @lock="frozen = $event"
          @done="emit('done', $event)"
        />
        <!-- 并发修改不自动覆盖。 -->
        <OsCard
          v-if="conflict"
          ref="compared"
          class="issue-conflict"
          tabindex="-1"
          :title="label('conflict')"
        >
          <PersonnelCompare :rows="form.comparison.value" conflict />
          <div class="issue-choice">
            <a-button @click="form.resolve(false)">
              {{ label('useLatest') }}
            </a-button>
            <a-button type="primary" @click="form.resolve(true)">
              {{ label('keepMine') }}
            </a-button>
          </div>
        </OsCard>
        <!-- 没办成的原因，和能接着做的事放在一起。 -->
        <OsNotice v-if="notice" ref="failureNote" kind="bad">
          {{ notice.message }}
          <div v-if="notice.caseId || notice.refresh" class="issue-choice">
            <a-button v-if="notice.caseId" @click="emit('view', notice.caseId)">
              {{ label('viewOriginal') }}
            </a-button>
            <a-button v-if="notice.refresh" @click="form.refresh">
              {{ label('refresh') }}
            </a-button>
          </div>
        </OsNotice>
        <!-- 回执不明时只能核对原来那一次，不能再发。 -->
        <div v-if="checking" class="issue-bar">
          <OsStatus kind="warn">{{ label('checkResult') }}</OsStatus>
          <a-button :loading="busy" @click="form.recheck">
            {{ label('recheck') }}
          </a-button>
        </div>
        <div v-else-if="ready" class="issue-bar">
          <a-button v-if="!edit" :disabled="busy" @click="flush(true)">
            {{ label('save') }}
          </a-button>
          <a-button
            class="issue-main"
            type="primary"
            :loading="busy"
            :disabled="!!notice?.refresh"
            @click="prepare"
          >
            {{ label(edit ? 'apply' : proxy ? 'sendProxy' : 'send') }}
          </a-button>
          <OsStatus v-if="dirty" kind="warn">{{ label('dirty') }}</OsStatus>
        </div>
      </div>
    </PersonnelState>
  </Drawer>
  <Confirm
    :title="
      edit
        ? label('apply')
        : label(proxy ? 'proxyConfirm' : 'sendConfirm', {
            name: values.name ?? '',
          })
    "
  >
    <p>{{ summary }}</p>
    <p v-if="['reuse', 'restore', 'create'].includes(login)">{{ t(login) }}</p>
    <p>{{ label(edit ? 'changeHint' : proxy ? 'proxyHint' : 'sendHint') }}</p>
  </Confirm>
  <Discard
    :title="label('unsaved')"
    :confirm-text="label('discard')"
    :cancel-text="label('continue')"
  />
</template>

<style scoped>
/* 各块上下排开，间距一致 */
.issue,
.issue-form {
  display: flex;
  flex-direction: column;
  gap: var(--os-s3);
  min-width: 0;
  line-height: var(--os-lh);
}

.issue-form {
  padding: 0;
  margin: 0;
  border: 0;
}

/* 一行写清这张单，放不下就换行 */
.issue-head,
.issue-seats,
.issue-choice {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2) var(--os-s3);
  align-items: center;
}

.issue-head > .ant-btn-link {
  padding-inline: 0;
  color: var(--os-ink);
}

/* 余额和其他资料同一字号 */
.issue-seats {
  font-size: var(--os-t-sm);
}

/* 不常用的入口靠右，不和主要内容抢位置 */
.issue-old {
  margin-left: auto;

  @media (width <= 760px) {
    margin-left: 0;
  }
}

.issue-hint {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

p.issue-hint {
  margin-bottom: var(--os-s3);
}

/* 每个缺项一行：按钮跳过去，旁边写原因 */
.issue-errors {
  padding: 0;
  margin: var(--os-s2) 0 0;
  list-style: none;
}

.issue-errors li {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s1) var(--os-s2);
  align-items: center;
  padding: var(--os-s1) 0;
}

/* 核对按钮和结果并排，结果字多时占满剩下的宽度 */
.issue-account {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2) var(--os-s3);
  align-items: center;
}

.issue-result {
  flex: 1 1 260px;
}

/* 带出的内容用一条线和要填的分开 */
.issue-carried {
  display: flex;
  flex-direction: column;
  gap: var(--os-s3);
  padding-top: var(--os-s3);
  border-top: var(--os-bw) solid var(--os-line);
}

.issue-carried h3 {
  margin: 0;
  font-size: var(--os-t-md);
  font-weight: var(--os-w-bold);
}

.issue-choice {
  margin-top: var(--os-s3);
}

/* 操作条贴住抽屉底边，铺满左右，按钮放不下就换行 */
.issue-bar {
  position: sticky;
  bottom: calc(-1 * var(--os-s4));
  z-index: 2;
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2) var(--os-s3);
  align-items: center;
  padding: var(--os-s3) var(--os-s4);
  margin: 0 calc(-1 * var(--os-s4)) calc(-1 * var(--os-s4));
  background: var(--os-surface);
  border-top: var(--os-bw) solid var(--os-line);
}

/* 手机上按钮平分一行，够手指按 */
.issue-bar > .ant-btn {
  @media (width <= 760px) {
    flex: 1 1 130px;
    min-height: var(--os-ctl);
  }
}

.issue :deep(:is(.ant-btn, .ant-checkbox-wrapper)) {
  @media (width <= 760px) {
    align-items: center;
    min-height: var(--os-ctl);
  }
}
</style>
