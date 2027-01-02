<script setup lang="ts">
import type { Detail } from '../issue';
import type { EntryRow } from '../list';

// 图 17 的 HR 代录和当面核对。表单、材料、比对沿用本人填写页。
import type { MaterialPart } from '#/api';
import type { EntryData } from '#/views/app/my-entry/shared';

import { computed, onMounted, ref, shallowRef } from 'vue';

import { useVbenDrawer, useVbenModal } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { personnelFailure, personnelMessage, usePersonnel } from '#/api';
import {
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
} from '#/views/app/personnel/shared';

import OsCard from '../../../../components/os/os-card.vue';
import OsNotice from '../../../../components/os/os-notice.vue';
import { useSeen } from '../../../../components/os/seen';
import { photoHints } from '../../my-entry/material-view';
import { entryMaterials } from '../../my-entry/shared/fields';
import { unitText } from '../issue-schema';
import { label } from '../presentation';
import { sendOnce } from '../session';
import { verificationTime } from '../verify/display';
import { itemLabel, leftText, missingGroups } from './missing';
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
import ProxyChecks from './proxy-checks.vue';
import ProxyHead from './proxy-head.vue';
import ProxyLeft from './proxy-left.vue';
import WideFacts from './wide-facts.vue';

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
const failureNote = useSeen(message); // 失败说明，出现时滚到眼前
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
// 代录说明只列当前可见的安排、工资和交件情况。
const facts = computed(() => {
  const { arrangement, handler, names, submittedAt, zone } = detail.value ?? {};
  const place = [
    names?.store ?? props.row.storeName,
    names?.position ?? props.row.positionName,
  ];
  const values = {
    proxyPosition: place.filter(Boolean).join(' · '),
    proxyDate: arrangement?.date || props.row.effectiveOn,
    amount:
      arrangement?.salary && `${arrangement.salary}${unitText(arrangement)}`,
    proxyHandler: handler,
    lastSubmitted: submittedAt && verificationTime(submittedAt, zone),
  };
  return Object.entries(values).flatMap(([key, value]) =>
    value ? [{ key, label: label(key), value }] : [],
  );
});
const canSave = computed(() => !meeting && data.value.allowed.length > 0); // 有可填写资料
const canFinish = computed(() => canSave.value || items.value.length > 0); // 也可只重新签认安排

// 还差什么只整理已有校验的结果，当面核对另看原件、逐项核对和说明。
const remaining = computed(() => {
  const shown = proof.value;
  const photos = meeting ? (detail.value?.originals ?? []) : [];
  return missingGroups({
    fields: meeting ? [] : missingEntry(data.value),
    unopened: photos.flatMap(({ category }) =>
      category && !shown[category] ? [materialSlot(category)] : [],
    ),
    unchecked: items.value.filter((item) => !checked.value.includes(item)),
    reason: meeting && !explanation.value.trim(),
  });
});
// 当面核对写无法登录的原因，本人提出异议时写更正说明。
const explain = computed(() => {
  if (meeting) return 'loginReason';
  return detail.value?.dispute === 'CHECK' ? 'correctionReason' : undefined;
});
// 有效期和持卡人写在对应照片的提示里，看不到那张照片时才单独列出。
const extraHints = computed(() => {
  if (meeting) return [];
  const shown = new Set(entryMaterials(data.value).map((row) => row.category));
  const hinted = (key: string) => data.value.hints?.[key];
  return [
    { key: 'identity.expiry', slots: ['ID_BACK', 'ID_BOTH'] },
    { key: 'bank.holder', slots: ['BANK_CARD'] },
  ]
    .filter(({ key, slots }) => hinted(key) && !slots.some((s) => shown.has(s)))
    .map(({ key }) => key);
});

// 说明和主按钮按当面核对、修改代录、第一次代录三种情况取词。
const wording: Record<string, { finish: string; notice: string }> = {
  EDIT_PROXY: { finish: 'proxyEdit', notice: 'proxyWarning' },
  WITNESS: { finish: 'WITNESS', notice: 'witnessHint' },
};
const { finish, notice } = wording[props.action] ?? {
  finish: 'proxyFinish',
  notice: 'proxyNotice',
};
// 本行没有授权的动作不出现。
const may = (action: string) =>
  !meeting && !!props.row.actions?.includes(action);
const canArrange = computed(() => may('EDIT_JOB'));
const canReturn = computed(() => may('BY_SELF'));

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
    message.value = personnelMessage(error, 'failed');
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

// 定位到与识别项目对应的资料，逐项核对的定位到那个按钮。
function locate(key: string, group = '') {
  const name = group === 'check' ? 'check' : 'entry';
  const element = [
    ...document.querySelectorAll<HTMLElement>(`[data-${name}]`),
  ].find((el) => el.dataset[name] === key);
  element?.scrollIntoView({ block: 'center' });
  const control = element?.querySelector<HTMLElement>('input, textarea');
  (control ?? element)?.focus();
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
    const hint = label(meeting ? 'witnessError' : 'proxyMissing');
    message.value = [hint, leftText(remaining.value)].filter(Boolean).join(' ');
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
      <div class="proxy-page">
        <ProxyHead
          :detail="detail"
          :meeting="meeting"
          :row="row"
          @back="drawer.close()"
        />
        <!-- 走到哪一步、这一页要做什么 -->
        <PersonnelSteps :current="meeting ? 4 : 1" />
        <OsNotice>{{ label(notice) }}</OsNotice>
        <ProxyLeft
          v-if="canSave || items.length > 0"
          :groups="remaining"
          :meeting="meeting"
          @locate="locate"
        />
        <!-- 只给有权限看的安排，改工资另去用工安排 -->
        <OsCard v-if="facts.length > 0" :title="label('proxyNote')">
          <WideFacts :rows="facts">
            <template v-if="canArrange" #amount="{ row: fact }">
              {{ fact.value }}
              <a-button
                class="proxy-pay"
                type="link"
                :disabled="busy || checking"
                @click="leave('arrange')"
              >
                {{ label('updatePay') }}
              </a-button>
            </template>
          </WideFacts>
        </OsCard>
        <!-- 开放的字段和材料按当前代次重新计算。 -->
        <div class="proxy-page" :inert="busy || checking || conflict">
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
          <!-- 照片识别和填写不一致时只提醒，不拦提交 -->
          <EntryRecognition v-if="!meeting" :data="data" @edit="locate" />
          <OsNotice v-if="extraHints.length > 0">
            <strong>{{ $t('osEntry.proxy.hints') }}</strong>
            <div v-for="key in extraHints" :key="key">
              {{ itemLabel(key) }} · {{ data.hints?.[key] }}
            </div>
          </OsNotice>
          <ProxyChecks
            v-if="items.length > 0 || explain"
            v-model="explanation"
            :checked="checked"
            :explain="explain"
            :items="items"
            :meeting="meeting"
            @toggle="toggle"
          />
        </div>
        <!-- 结果没查清不算出错，其余失败要马上读出。 -->
        <OsNotice
          v-if="message"
          ref="failureNote"
          :kind="checking ? 'note' : 'bad'"
          role="alert"
        >
          {{ message }}
        </OsNotice>
        <!-- 两个人同时改时先对照，选定以前不能保存。 -->
        <OsCard v-if="conflict" :title="label('showComparison')">
          <PersonnelCompare
            v-if="comparison.length > 0"
            :rows="comparison"
            conflict
          />
          <p v-else class="proxy-same">{{ $t('osEntry.proxy.same') }}</p>
          <!-- 用最新内容会放弃本次填写，保留的要重新提交 -->
          <div class="proxy-choice">
            <a-button
              :type="meeting ? 'primary' : 'default'"
              @click="resolve(false)"
            >
              {{ label('useLatest') }}
            </a-button>
            <a-button v-if="!meeting" type="primary" @click="resolve(true)">
              {{ label('keepMine') }}
            </a-button>
          </div>
        </OsCard>
        <!-- 结果没查清时只能查，不能再交一次 -->
        <div v-else-if="checking" class="proxy-bar">
          <a-button type="primary" :loading="busy" @click="submit(finishing)">
            {{ label('recheck') }}
          </a-button>
        </div>
        <!-- 底部只有一个主按钮，没有可办的事就不出现。 -->
        <div v-else-if="canSave || canReturn || canFinish" class="proxy-bar">
          <a-button v-if="canSave" :disabled="busy" @click="submit(false)">
            {{ label('save') }}
          </a-button>
          <a-button v-if="canReturn" :disabled="busy" @click="leave('self')">
            {{ label('BY_SELF') }}
          </a-button>
          <a-button
            v-if="canFinish"
            class="proxy-main"
            type="primary"
            :loading="busy"
            @click="prepare"
          >
            {{ label(finish) }}
          </a-button>
        </div>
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

<style scoped>
/* 各块上下排开，间距一致 */
.proxy-page {
  display: flex;
  flex-direction: column;
  gap: var(--os-s3);
  min-width: 0;
  line-height: var(--os-lh);
}

.proxy-pay {
  height: auto;
  padding-block: 0;

  @media (width <= 760px) {
    min-height: var(--os-ctl);
  }
}

.proxy-same {
  margin: 0;
}

/* 两种选法并排，放不下就换行 */
.proxy-choice {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  margin-top: var(--os-s3);
}

/* 操作条贴住面板底边，铺满左右，按钮放不下就换行，不横向撑开。 */
.proxy-bar {
  position: sticky;
  bottom: calc(-1 * var(--os-s4));
  z-index: 2;
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  padding: var(--os-s3) var(--os-s4);
  margin: 0 calc(-1 * var(--os-s4)) calc(-1 * var(--os-s4));
  background: var(--os-surface);
  border-top: var(--os-bw) solid var(--os-line);
}

.proxy-bar > *,
.proxy-choice > * {
  @media (width <= 760px) {
    flex: 1 1 auto;
    min-height: var(--os-ctl);
  }
}

/* 手机上主按钮单独占一行。 */
.proxy-bar > .proxy-main {
  @media (width <= 760px) {
    flex-basis: 100%;
  }
}
</style>
