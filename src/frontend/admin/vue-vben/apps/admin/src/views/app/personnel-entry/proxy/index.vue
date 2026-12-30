<script setup lang="ts">
import type { Detail } from '../issue';
import type { EntryRow } from '../list';

// 图 17 的 HR 代录和当面核对。表单、材料、比对沿用本人填写页。
import type { MaterialPart } from '#/api';
import type { EntryData } from '#/views/app/my-entry/shared';

import { computed, onMounted, ref, shallowRef } from 'vue';

import { useVbenDrawer, useVbenModal } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { personnelFailure, personnelMessage, usePersonnel } from '#/api';
import {
  entryLabel,
  EntryMaterials,
  EntryProfile,
  EntryRecognition,
  entryValue,
  missingEntry,
} from '#/views/app/my-entry/shared';
import {
  PersonnelCompare,
  PersonnelState,
  PersonnelSteps,
  PersonnelTag,
} from '#/views/app/personnel/shared';

import { photoHints } from '../../my-entry/material-view';
import { unitText } from '../issue-schema';
import { label } from '../presentation';
import { sendOnce } from '../session';
import { verificationTime } from '../verify/display';
import {
  materialCategory,
  materialSlot,
  proxyAllowed,
  proxyHints,
} from './permissions';
import {
  materialSources,
  mergeProxy,
  proxyChange,
  proxyDirty,
  uploadRequest,
  witnessRequest,
} from './proxy';

const props = defineProps<{
  action: string; // 代录或核对
  row: EntryRow; // 原单
}>();
const emit = defineEmits<{
  arrange: [];
  close: [];
  done: [];
  self: [];
  verify: [];
}>();
const api = usePersonnel().verify;
const save = sendOnce(api.SaveEntryProxy);
const witness = sendOnce(api.WitnessEntryProxy);
const meeting = props.action === 'WITNESS'; // 当面核对只读
const detail = shallowRef<Detail>(); // 获权正文
const state = ref<'failed' | 'loading' | 'ready'>('loading');
const data = ref<EntryData>({ values: {}, allowed: [] }); // 仅存活于本次页面
const errors = ref<string[]>([]); // 定位错误项
const proof = ref<Record<string, string>>({}); // 本次展示依据
const checked = ref<string[]>([]); // 已经逐项核实
const explanation = ref(''); // 无法登录或异议更正说明
const busy = ref(false); // 在途
const checking = ref(false); // 结果未知
const conflict = ref(false); // 必须核对最新稿
const message = ref(''); // 安全提示
let retry: (() => Promise<unknown>) | undefined; // 只核对原结果
let finishing = false; // 完成签送
const dirty = computed(
  () => !!detail.value && proxyDirty(detail.value, data.value),
); // 未保存的输入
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
const [Confirm, confirm] = useVbenModal({
  onConfirm() {
    confirm.close();
    void submit(true);
  },
});
const title = label(meeting ? 'WITNESS' : 'proxy');
const items = computed(() =>
  meeting
    ? (detail.value?.items?.flatMap((row) => (row.item ? [row.item] : [])) ??
      [])
    : Object.keys(detail.value?.checked ?? {}),
);
const names = computed(() =>
  [
    detail.value?.names?.store ?? props.row.storeName,
    detail.value?.names?.position ?? props.row.positionName,
  ]
    .filter(Boolean)
    .join(' · '),
);
// 说明区随当前可见的姓名、岗位、工资和代录原因展示。
const hasNote = computed(() => {
  const page = detail.value;
  const { employeeName, effectiveOn } = props.row;
  return (
    employeeName ||
    page?.values?.name ||
    effectiveOn ||
    names.value ||
    page?.arrangement?.date ||
    page?.handler ||
    page?.proxyReason ||
    page?.proxyDetail ||
    page?.arrangement?.salary
  );
});
const canSave = computed(() => !meeting && data.value.allowed.length > 0); // 有可填写资料
const canFinish = computed(() => canSave.value || items.value.length > 0); // 也可只重新签认安排

// 授权的照片控件逐件回执。
const sources = computed(() =>
  materialSources(
    detail.value ?? {},
    {
      read: api.ViewEntryMaterial,
      shown: api.AckEntryMaterialView,
    },
    proof.value,
  ),
);
// 冲突时仅比较最新仍可见的内容。
const comparison = computed(() =>
  data.value.allowed.flatMap((key) => {
    const before = detail.value?.values?.[key];
    const after = data.value.values[key];
    if (before === after) return [];
    return [
      {
        label: itemLabel(key),
        before: entryValue(key, before),
        after: entryValue(key, after),
      },
    ];
  }),
);

// 当面核对独有的证件有效期及持卡人。
function itemLabel(key: string) {
  if (key === 'bank.holder') return label('bankHolder');
  if (key === 'identity.expiry') return label('expiry');
  return entryLabel(key);
}

// 只解释已知的识别结果。
function recognition(page: Detail) {
  const hints: Record<string, string> = {};
  for (const [key, hint] of Object.entries(proxyHints(page.hints)))
    hints[key] = label(hint);
  return { ...hints, ...photoHints(hints) };
}

// 归单重读保留仍然允许填写的未保存输入。
function editableValues(page: Detail, allowed: string[], keep: boolean) {
  const current = page.values ?? {};
  const values = keep
    ? mergeProxy(
        detail.value?.values ?? {},
        data.value.values,
        current,
        allowed,
      )
    : { ...current };
  return values;
}

// 读取后不把已收回权限的卡片、展示凭据和旧勾选带入下一版本。
function apply(page: Detail, keep: boolean) {
  const allowed = meeting ? [] : proxyAllowed(page);
  const values = editableValues(page, allowed, keep);
  const uploaded =
    page.originals?.flatMap((item) =>
      item.category ? [materialSlot(item.category)] : [],
    ) ?? [];
  data.value = {
    allowed,
    values,
    uploaded,
    both: uploaded.includes('ID_BOTH'),
    recognized: page.recognizedValues,
    reasons: page.reasons,
    hints: recognition(page),
  };
  detail.value = page;
  checked.value = [];
  proof.value = {};
}

// 保存和归单后重新获取填写代次，不在浏览器递增版本。
async function read(keep = false) {
  if (!keep) state.value = 'loading';
  try {
    const page = await api.ReadEntryVerification({
      caseId: props.row.caseId,
      purpose: meeting ? 'WITNESS' : 'PROXY',
    });
    apply(page, keep);
    state.value = 'ready';
    return true;
  } catch (error) {
    message.value = personnelMessage(error);
    state.value = 'failed';
    return false;
  }
}

// 受控上传沿用共享分块请求号，失败由上传控件保留断点。
async function send(category: string, part: MaterialPart) {
  if (!detail.value || checking.value || conflict.value)
    throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
  const file = materialCategory(category, detail.value.categories);
  const body = uploadRequest(detail.value, file, part);
  try {
    return await api.UploadEntryProxyPhoto(body);
  } catch (error) {
    if (personnelFailure(error) === 409) await changed();
    throw error;
  }
}

// 转去办理其他事项前，先保存本单的代录输入。
function leave(action: 'arrange' | 'self') {
  if (busy.value || checking.value || conflict.value) return;
  if (dirty.value) return notification.info({ message: label('saveBefore') });
  if (action === 'self') emit('self');
  else emit('arrange');
}

// 手改字段只对当前可写集合生效。
function edit(key: string, value: string) {
  if (!data.value.allowed.includes(key)) return;
  data.value.values[key] = value;
  errors.value = errors.value.filter((item) => item !== key);
}

// 定位到与识别项目对应的资料。
function locate(key: string) {
  const element = [
    ...document.querySelectorAll<HTMLElement>('[data-entry]'),
  ].find((el) => el.dataset.entry === key);
  element?.scrollIntoView({ block: 'center' });
  element?.querySelector('input')?.focus();
}

// 核对项必须逐个确认，不能用一个总勾选代替。
function toggle(key: string) {
  checked.value = checked.value.includes(key)
    ? checked.value.filter((item) => item !== key)
    : [...checked.value, key];
}

// 正式提交前必须核对完整清单。
function prepare() {
  errors.value = meeting ? [] : missingEntry(data.value);
  const missing = items.value.some((item) => !checked.value.includes(item));
  if (
    errors.value.length > 0 ||
    missing ||
    (meeting && !explanation.value.trim())
  ) {
    message.value = label(meeting ? 'witnessError' : 'proxyMissing');
    if (errors.value[0]) locate(errors.value[0]);
    return;
  }
  confirm.open();
}

// 409 后并排对照，用户选择前不允许重发。
async function changed() {
  conflict.value = true;
  message.value = label('conflict');
  await read(true);
}

// 接受新版时放弃本地输入，保留本地时仍需重新确认。
function resolve(keep: boolean) {
  if (!keep && detail.value) apply(detail.value, false);
  conflict.value = false;
  message.value = '';
}

// 每次操作只构造一份冻结的原始请求。
function operation(page: Detail, finish: boolean) {
  if (meeting) {
    const body = witnessRequest(
      page,
      proof.value,
      checked.value,
      explanation.value,
    );
    return () => witness(body);
  }
  const body = proxyChange(page, data.value, finish, explanation.value);
  return () => save(body);
}

// 失败隐去原始输入，结果不明只能核对原回执。
async function submit(finish: boolean) {
  if (busy.value || !detail.value || conflict.value) return;
  busy.value = true;
  message.value = '';
  try {
    if (!checking.value) {
      finishing = finish;
      retry = operation(detail.value, finish);
    }
    if (!retry) return;
    await retry();
    checking.value = false;
    await success();
  } catch (error) {
    await failed(error);
  } finally {
    busy.value = false;
  }
}

// 只有保存成功才清理本地草稿。
async function success() {
  const outcome = finishing ? 'proxyDone' : 'saved';
  notification.success({
    message: label(meeting ? 'witnessDone' : outcome),
  });
  if (meeting) return emit('done');
  if (finishing) return emit('verify');
  await read();
}

// 业务冲突与原受理未知分开。
async function failed(error: unknown) {
  const code = personnelFailure(error);
  checking.value = code === 'network' || code === 503;
  if (code === 409) return changed();
  if (checking.value) {
    message.value = label('checkResult');
    return;
  }
  message.value =
    meeting && code === 400 ? label('witnessError') : personnelMessage(error);
}

onMounted(() => {
  drawer.open();
  void read();
});
</script>

<template>
  <Drawer
    :title="title"
    class="w-full max-w-[1320px]"
    content-class="bg-background p-4"
    :footer="false"
  >
    <PersonnelState :state="state" :message="message" @retry="read(true)">
      <div class="flex flex-col gap-3">
        <section class="bg-card flex items-center gap-3 rounded-md p-3">
          <a-button type="link" @click="drawer.close()">
            ‹ {{ label('back') }}
          </a-button>
          <strong>{{ title }}</strong>
          <PersonnelTag :value="detail?.progress || row.progress" />
          <a-tag v-if="detail?.confirmation" color="orange">
            {{ detail.confirmation }}
          </a-tag>
        </section>
        <PersonnelSteps :current="meeting ? 4 : 1" />
        <p class="m-0 rounded-md bg-amber-50 p-3 text-amber-950">
          {{
            label(
              meeting
                ? 'witnessHint'
                : action === 'EDIT_PROXY'
                  ? 'proxyWarning'
                  : 'proxyNotice',
            )
          }}
        </p>
        <a-card v-if="hasNote" :title="label('proxyNote')" :bordered="false">
          <div class="grid gap-5 md:grid-cols-3">
            <div v-if="row.employeeName || detail?.values?.name">
              {{ label('proxyEmployee') }}
              {{ row.employeeName || detail?.values?.name }}
            </div>
            <div v-if="names">{{ label('proxyPosition') }} {{ names }}</div>
            <div v-if="detail?.arrangement?.date || row.effectiveOn">
              {{ label('proxyDate') }}
              {{ detail?.arrangement?.date || row.effectiveOn }}
            </div>
            <div v-if="detail?.submittedAt">
              {{ label('lastSubmitted') }}
              {{ verificationTime(detail.submittedAt, detail.zone) }}
            </div>
            <div v-if="detail?.handler">
              {{ label('proxyHandler') }} {{ detail.handler }}
            </div>
            <div
              v-if="
                detail?.proxyReason &&
                ['NO_COMPUTER', 'NO_LOGIN', 'OTHER'].includes(
                  detail.proxyReason,
                )
              "
            >
              {{ label('proxyKind') }} {{ label(detail.proxyReason) }}
            </div>
            <div v-if="detail?.proxyDetail">
              {{ label('proxyDetail') }} {{ detail.proxyDetail }}
            </div>
            <div v-if="detail?.arrangement?.salary">
              {{ label('amount') }} {{ detail.arrangement.salary
              }}{{ unitText(detail.arrangement) }}
              <a-button
                v-if="!meeting && row.actions?.includes('EDIT_JOB')"
                type="link"
                :disabled="busy || checking"
                @click="leave('arrange')"
              >
                {{ label('updatePay') }}
              </a-button>
            </div>
          </div>
        </a-card>
        <!-- 开放的字段和材料按当前代次重新计算。 -->
        <div class="flex flex-col gap-3" :inert="busy || checking || conflict">
          <EntryProfile
            :data="data"
            :errors="errors"
            :summary="meeting"
            @change="edit"
          />
          <EntryMaterials
            :data="data"
            :summary="meeting"
            :errors="errors"
            :sources="sources"
            :send="meeting ? undefined : send"
            @uploaded="read(true)"
            @both="data.both = $event"
          />
          <EntryRecognition v-if="!meeting" :data="data" @edit="locate" />
          <template v-if="!meeting">
            <template
              v-for="key in ['identity.expiry', 'bank.holder']"
              :key="key"
            >
              <span v-if="data.hints?.[key]">
                {{ itemLabel(key) }} · {{ data.hints[key] }}
              </span>
            </template>
          </template>
          <a-card
            v-if="items.length > 0 || meeting || detail?.dispute === 'CHECK'"
            :bordered="false"
          >
            <p v-if="meeting">{{ label('openPhotos') }}</p>
            <div class="mb-4 flex flex-wrap gap-3">
              <a-button
                v-for="key in items"
                :key="key"
                :aria-pressed="checked.includes(key)"
                :type="checked.includes(key) ? 'primary' : 'default'"
                @click="toggle(key)"
              >
                {{ itemLabel(key) }} ·
                {{
                  label(checked.includes(key) ? 'checked' : 'confirmChecked')
                }}
              </a-button>
            </div>
            <label v-if="meeting || detail?.dispute === 'CHECK'">
              {{ label(meeting ? 'loginReason' : 'correctionReason') }}
              <a-textarea
                v-model:value="explanation"
                :maxlength="500"
                :rows="2"
              />
            </label>
          </a-card>
        </div>
        <div v-if="message" role="alert" class="text-destructive">
          {{ message }}
        </div>
        <a-card v-if="conflict" :title="label('showComparison')">
          <PersonnelCompare :rows="comparison" conflict />
          <a-space class="mt-3">
            <a-button @click="resolve(false)">
              {{ label('useLatest') }}
            </a-button>
            <a-button v-if="!meeting" @click="resolve(true)">
              {{ label('keepMine') }}
            </a-button>
          </a-space>
        </a-card>
        <a-space v-else class="bg-card sticky bottom-0 p-3">
          <a-button
            v-if="checking"
            type="primary"
            :loading="busy"
            @click="submit(finishing)"
          >
            {{ label('recheck') }}
          </a-button>
          <template v-else>
            <a-button v-if="canSave" :disabled="busy" @click="submit(false)">
              {{ label('save') }}
            </a-button>
            <a-button
              v-if="!meeting && row.actions?.includes('BY_SELF')"
              :disabled="busy"
              @click="leave('self')"
            >
              {{ label('BY_SELF') }}
            </a-button>
            <a-button
              v-if="canFinish"
              type="primary"
              :loading="busy"
              @click="prepare"
            >
              {{
                label(
                  meeting
                    ? 'WITNESS'
                    : action === 'EDIT_PROXY'
                      ? 'proxyEdit'
                      : 'proxyFinish',
                )
              }}
            </a-button>
          </template>
        </a-space>
      </div>
    </PersonnelState>
  </Drawer>
  <Discard
    :title="label('unsaved')"
    :confirm-text="label('discard')"
    :cancel-text="label('continue')"
  />
  <Confirm :title="title">
    {{ label(meeting ? 'witnessConfirm' : 'proxyHint') }}
  </Confirm>
</template>
