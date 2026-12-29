<script setup lang="ts">
import type { Field, Values } from './issue';
// 图 11、12 的发起、修改和冲突处理。抽屉关闭后销毁本次编辑状态。
import type { Directory } from './issue-schema';
import type { EntryRow } from './list';
import type { Former } from './rehire/binding';

import { computed, onMounted, ref } from 'vue';

import { useVbenDrawer, useVbenModal } from '@vben/common-ui';

import {
  PersonnelCompare,
  PersonnelState,
  PersonnelSteps,
  PersonnelTag,
} from '#/views/app/personnel/shared';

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
const account = computed(() =>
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
    { name: 'newCase', schema: account.value },
    { name: 'job', schema: job.value },
    { name: 'pay', schema: pay.value },
  ].filter((section) => section.schema.length),
);
// 按正在显示的公司、门店、岗位名称说明操作对象。
const summary = computed(() =>
  label('summary', {
    store:
      options.value.stores?.find((item) => item.value === values.value.store)
        ?.label ?? '',
    position: post.value?.positionName ?? '',
    start: values.value.start ?? '',
  }),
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
  el?.focus();
}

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
      <div class="flex flex-col gap-3">
        <section class="bg-card flex items-center gap-3 rounded-md p-3">
          <a-button type="link" @click="drawer.close()">
            ‹ {{ former ? t('back') : label('back') }}
          </a-button>
          <strong>{{ title }}</strong>
          <PersonnelTag :value="row.progress ?? 'DRAFT'" />
        </section>
        <PersonnelSteps :current="0" />
        <FormerProfile v-if="former" :former="former" />
        <div
          v-if="
            !former &&
            !edit &&
            !target &&
            !row.draftTarget &&
            !frozen &&
            form.allowed.value.includes('login')
          "
          class="bg-card p-2"
        >
          <a-button
            :disabled="busy || checking"
            type="link"
            @click="checkingOld = !checkingOld"
          >
            {{ t(checkingOld ? 'returnNew' : 'proofTitle') }}
          </a-button>
        </div>
        <!-- 顶部问题摘要，点击直达对应控件。 -->
        <div
          v-if="errors.length > 0"
          role="alert"
          class="rounded-md border border-red-200 bg-red-50 p-3 text-red-800"
        >
          {{ label('missing', { count: errors.length }) }}
          <a-button
            v-for="field in errors"
            :key="field"
            size="small"
            class="ml-2"
            @click="locate(field)"
          >
            {{ label(field === 'position' ? 'post' : field) }}
          </a-button>
          <div v-for="field in errors" :key="`hint${field}`">
            {{ form.problem(field) }}
          </div>
        </div>
        <div v-if="edit" class="rounded-md bg-amber-50 p-3 text-amber-950">
          {{ label('companyLocked') }}
        </div>
        <fieldset
          :disabled="busy || checking || !!conflict"
          class="m-0 flex min-w-0 flex-col gap-3 border-0 p-0"
          :inert="busy || checking || !!conflict || frozen"
        >
          <a-card
            v-for="section in sections"
            :key="section.name"
            :bordered="false"
          >
            <template #title>
              {{ label(section.name) }}
              <small
                v-if="section.name === 'job'"
                class="text-muted-foreground ml-3 font-normal"
              >
                {{ label('jobHint') }}
              </small>
            </template>
            <EntryFields
              ref="fields"
              :schema="section.schema"
              :values="values"
              @change="change"
            />
            <!-- 新建时核对本人账号。 -->
            <a-space
              v-if="
                section.name === 'newCase' &&
                form.allowed.value.includes('login') &&
                form.allowed.value.includes('name')
              "
            >
              <a-button @click="flush(false)">
                {{ label('checkLogin') }}
              </a-button>
              {{
                ['reuse', 'restore', 'create'].includes(login)
                  ? t(login)
                  : label(login || 'noAccount')
              }}
              <a-checkbox
                v-if="login === 'existing'"
                :checked="form.selectedAccount.value"
                @update:checked="form.selectAccount"
              >
                {{ label('useAccount', { login: values.login ?? '' }) }}
              </a-checkbox>
            </a-space>
            <section
              v-if="section.name === 'job' && post"
              class="bg-primary/5 rounded-md border p-4"
            >
              <strong>{{ label('automatic') }}</strong>
              <div class="my-4 grid gap-4 md:grid-cols-3">
                <div v-if="post.organizationPath">
                  {{ label('organization') }} {{ post.organizationPath }}
                </div>
                <div v-if="post.departmentName">
                  {{ label('department') }} {{ post.departmentName }}
                </div>
                <div v-if="post.worksiteName">
                  {{ label('worksite') }} {{ post.worksiteName }}
                </div>
              </div>
              <EntryFields
                ref="fields"
                v-if="manager.length > 0"
                :schema="manager"
                :values="values"
                @change="change"
              />
              <!-- 编制只作提示，审批时由系统复核。 -->
              <div v-if="post.free !== undefined">
                {{ label('balance') }}
                <strong
                  :class="post.free > 0 ? 'text-green-700' : 'text-red-600'"
                >
                  {{ label('free', { free: post.free }) }}
                </strong>
                <span
                  v-if="
                    post.limit !== undefined &&
                    post.used !== undefined &&
                    post.held !== undefined
                  "
                  class="text-muted-foreground ml-3"
                >
                  {{
                    label('capacity', {
                      limit: post.limit,
                      used: post.used,
                      held: post.held,
                    })
                  }}
                </span>
              </div>
              <div
                v-if="hasShortage(values, post)"
                class="mt-3 rounded-md bg-amber-50 p-3 text-amber-950"
              >
                {{ label('shortage') }}
              </div>
            </section>
          </a-card>
          <div v-if="!edit" class="rounded-md bg-blue-50 p-3 text-blue-950">
            {{ label(proxy ? 'proxyHint' : 'notice') }}
          </div>
        </fieldset>
        <OldStaff
          v-if="checkingOld"
          :directory="options"
          :prepare="original"
          @lock="frozen = $event"
          @done="emit('done', $event)"
        />
        <!-- 并发修改不自动覆盖。 -->
        <a-card v-if="conflict" :title="label('conflict')">
          <PersonnelCompare :rows="form.comparison.value" conflict />
          <a-space class="mt-3">
            <a-button @click="form.resolve(false)">
              {{ label('useLatest') }}
            </a-button>
            <a-button type="primary" @click="form.resolve(true)">
              {{ label('keepMine') }}
            </a-button>
          </a-space>
        </a-card>
        <div v-if="notice" role="alert" class="text-destructive">
          {{ notice.message }}
          <a-button
            v-if="notice.caseId"
            type="link"
            @click="emit('view', notice.caseId)"
          >
            {{ label('viewOriginal') }}
          </a-button>
          <a-button v-if="notice.refresh" type="link" @click="form.refresh">
            {{ label('refresh') }}
          </a-button>
        </div>
        <div
          class="bg-card sticky bottom-0 flex items-center gap-3 rounded-md p-3"
        >
          <template v-if="checking">
            {{ label('checkResult')
            }}<a-button :loading="busy" @click="form.recheck">
              {{ label('recheck') }}
            </a-button>
          </template>
          <template
            v-else-if="
              !checkingOld && !conflict && form.allowed.value.length > 0
            "
          >
            <a-button v-if="!edit" :disabled="busy" @click="flush(true)">
              {{ label('save') }}
            </a-button>
            <a-button
              type="primary"
              :loading="busy"
              :disabled="!!notice?.refresh"
              @click="prepare"
            >
              {{ label(edit ? 'apply' : proxy ? 'sendProxy' : 'send') }}
            </a-button>
            <span v-if="dirty" class="text-orange-600">{{
              label('dirty')
            }}</span>
          </template>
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
