<script setup lang="ts">
import type { DailyRow } from '../roster-daily';
import type { Assets, Draft, Entry, Field } from './change';
import type { Current } from './flow';

// 详情内办理，关闭即释放草稿和上传引用。
import type { MaterialPart } from '#/api';

import { computed, onMounted, ref, shallowRef } from 'vue';

import { useVbenModal } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { personnelCommand, personnelFailure, usePersonnel } from '#/api';
import { OsNotice, OsStatus } from '#/components/os';

import { PersonnelCompare, PersonnelState, PersonnelUpload } from '../shared';
import { maskedText } from '../shared/masked-value';
import {
  cardDigits,
  changeInput,
  fieldsFor,
  materialSlots,
  numberKey,
  profileIssue,
  refusedNumber,
} from './change';
import { loadBasis, materialInput, saveChange } from './flow';
import { documentName, reasonSchema, schemaFor, label as t } from './form';

import '../roster-look.css';

const props = defineProps<{
  entry: Entry; // 修改入口
  read: () => Promise<DailyRow>; // 原工作重读
  row: DailyRow; // 当前获权工作
  today?: string; // 业务日期
}>();
const emit = defineEmits<{ close: []; refresh: [] }>();
const { roster } = usePersonnel();
const choices = fieldsFor(props.row.actions ?? [], props.entry); // 可申请资料
const preferred =
  props.row.fields?.['identity.missing'] === 'true' && choices.includes('ID');
const first = choices[0];
if (!first) throw new Error('PER_FORBIDDEN');
const field = ref<Field>(preferred ? 'ID' : first); // 先处理补证
const current = shallowRef<Current>(); // 当前范围和原值
const draft = ref<Draft>({}); // 只在窗口内保留
const busy = ref(false); // 点击锁
const error = ref(''); // 安全提示
const refused = ref(''); // 被退回的号码只在本次输入期间比对
const reloaded = ref(false); // 冲突后是否成功获取最新版本
const conflict = ref(false); // 冲突等待确认
const unknown = ref(false); // 未知时只能查
const done = ref(''); // 已送审或已保存
const assets = ref<Assets>({}); // 已归单材料
const versions = new Map<string, string>(); // 同一窗口的上次归单版本
const slots = computed(() =>
  materialSlots(field.value, current.value?.missing, draft.value.kind),
);
const title = computed(() =>
  $t(`personnelProfile.${props.entry}`, { name: props.row.fields?.name ?? '' }),
);
// 缺件时区分卡片和证件。
const hint = computed(() => {
  if (!current.value?.missing) return `${props.entry}Hint`;
  return field.value === 'CARD' ? 'missingCard' : 'missingId';
});
// 按本次办理方式标明下一步。
const button = computed(() => {
  if (field.value === 'CARD') return 'verify';
  return field.value === 'PHONE' ? 'save' : 'submit';
});
const [Modal, modal] = useVbenModal({
  openAutoFocus: true, // 打开后键盘从窗口里开始走
  onBeforeClose: () => !busy.value,
  onOpenChange(open) {
    if (open) return;
    if (done.value || unknown.value) emit('refresh');
    else emit('close');
  },
});
// 获得依据后挂载控件，切换姓名和证件时重新构建。
const [Form, form] = useVbenForm({
  layout: 'vertical', // 名称写在输入框上面，手机上不挤
  schema: schemaFor(field.value, {
    today: props.today,
    kind: props.row.fields?.['identity.kind'],
    missing: !!preferred,
  }),
  handleValuesChange: sync,
  showDefaultActions: false,
  wrapperClass: 'grid-cols-1',
});
const [Reason, reason] = useVbenForm({
  layout: 'vertical',
  schema: reasonSchema(),
  showDefaultActions: false,
  wrapperClass: 'grid-cols-1',
});

// 改证件种类后须选择相符的资料页。
function sync(values: Draft) {
  if (values.kind && draft.value.kind && draft.value.kind !== values.kind)
    assets.value = {};
  draft.value = { ...draft.value, ...values };
  if (refused.value && refused.value !== numberKey(field.value, draft.value)) {
    refused.value = '';
    error.value = '';
  }
}

// 版本以重读回执为准，不恢复照片和原文。
function restore(target: Current) {
  versions.clear();
  assets.value = { ...target.assets };
  for (const [category, asset] of Object.entries(target.assets)) {
    if (asset.assetEdition)
      versions.set(`${field.value}/${category}`, asset.assetEdition);
  }
}

// 资料变动后原件不得自动套用。
async function load(latest = false) {
  reloaded.value = false;
  try {
    const row = latest ? await props.read() : props.row;
    if (!fieldsFor(row.actions ?? [], props.entry).includes(field.value))
      return deny();
    const target = await loadBasis(roster, row, field.value, props.today);
    // 证明或卡照可以独立替换，工作依据不变时仍以最新归单版为准。
    restore(target);
    current.value = target;
    reloaded.value = latest;
    error.value = latest ? 'changed' : '';
    if (!latest) draft.value = { kind: target.kind || 'CN_ID' };
  } catch (error_) {
    error.value = issue(error_);
    if (error.value === 'transfer') deny();
  }
}

// 限于当前人和动作的安全提示。
function issue(cause: unknown) {
  const code = personnelFailure(cause);
  const reason =
    cause && typeof cause === 'object' && Reflect.get(cause, 'reason');
  if (code === 403) notification.error({ message: t('transfer') });
  return profileIssue({
    code: typeof code === 'number' ? code : undefined,
    reason,
  });
}

// 权限变化不再保留旧资料。
function deny() {
  current.value = undefined;
  draft.value = {};
  assets.value = {};
  error.value = 'transfer';
}

// 不同字段分别发起申请。
async function choose(next: Field) {
  if (busy.value || next === field.value || !choices.includes(next)) return;
  busy.value = true;
  try {
    // 先重置两份仍挂载的表单，卸载后重置会等待下一次挂载。
    await Promise.all([form.resetForm(), reason.resetForm()]);
    field.value = next;
    refused.value = '';
    current.value = undefined;
    form.setState({
      schema: schemaFor(next, {
        today: props.today,
        missing: !!preferred,
        kind: props.row.fields?.['identity.kind'],
      }),
    });
    await load();
  } finally {
    busy.value = false;
  }
}

// 替换材料时立即使上一张失效。
async function upload(category: string, part: MaterialPart) {
  const id = `${field.value}/${category}`;
  delete assets.value[category];
  const slot = { field: field.value, category, edition: versions.get(id) };
  if (!current.value) throw new Error('PER_FORBIDDEN');
  return roster.UploadProfileMaterial(materialInput(current.value, slot, part));
}

// 仅接收归单后的定位，不保留文件或原名。
function attached(category: string, receipt: unknown) {
  const { assetId, assetEdition } = receipt as Assets[string];
  if (!assetId || !assetEdition) return;
  versions.set(`${field.value}/${category}`, assetEdition);
  assets.value[category] = { assetId, assetEdition };
}

// 每项保留原值与输入，空缺项不从其他资料补回。
function item(key: string, before?: string, after?: string) {
  return { label: t(key), before, after };
}

// 旧号码只显示遮住的样子，没有这一项权限时不出现。
function previousNumber({ missing, tail }: Current) {
  if (missing) return t('missing');
  return tail === undefined ? undefined : maskedText(tail);
}

// 展示获权现值和本次输入，缺项不恢复旧号。
const rows = computed(() => {
  const prev = current.value;
  if (!prev) return [];
  const { value, phone, number, kind } = draft.value;
  if (field.value === 'NAME') return [item('NAME', prev.name, value)];
  if (field.value === 'PHONE') return [item('oldPhone', prev.phone, phone)];
  const old = previousNumber(prev);
  if (field.value === 'CARD') return [item('oldCard', old, number)];
  return [
    item('kind', prev.kind && documentName(prev.kind), documentName(kind)),
    item('ID', old, value),
  ];
});

// 未确认时只重读当前依据，不能用待核状态代替本次提交成功。
async function check() {
  await load(true);
  if (!current.value?.pending) {
    error.value = 'unknown';
    return;
  }
  error.value = current.value.missing ? 'missingCard' : 'pending';
}

type Request = NonNullable<ReturnType<typeof changeInput>>;
const send = personnelCommand<Request, { state?: string }>(
  (input) => saveChange(roster, input),
  async () => ({ done: false }),
);

// 立即读取最新输入，避免表单防抖遗漏最后修改。
async function collect() {
  const [body, why] = await Promise.all([form.validate(), reason.validate()]);
  if (!body.valid || !why.valid || !current.value) return;
  sync({ ...(await form.getValues()), ...(await reason.getValues()) });
  const input = changeInput(
    field.value,
    current.value,
    draft.value,
    assets.value,
  );
  if (!input) error.value = invalid();
  return input;
}

// 明确指出卡号格式问题。
function invalid() {
  if (field.value === 'CARD' && !cardDigits(draft.value.number))
    return 'invalidCard';
  return field.value === 'PHONE' ? 'phoneInvalid' : 'invalid';
}

// 已知冲突先显示最新资料，未知结果不能再提交。
async function failed(cause: unknown) {
  const code = personnelFailure(cause);
  unknown.value = code === 'network' || code === 503;
  error.value = unknown.value ? 'unknown' : issue(cause);
  if (refusedNumber(error.value)) {
    refused.value = numberKey(field.value, draft.value);
    return;
  }
  if (code !== 409) return;
  conflict.value = true;
  await load(true);
}

// 返回进度，禁止将换卡申请直接显示为在用卡。
function status() {
  if (field.value === 'PHONE') return 'saved';
  if (field.value === 'CARD')
    return current.value?.missing ? 'missingCard' : 'pending';
  return 'submitted';
}

// 等待回执或发生冲突时不能提交。
async function submit() {
  if (busy.value || conflict.value || unknown.value) return;
  if (!current.value || current.value.pending) return;
  busy.value = true;
  try {
    const input = await collect();
    if (!input || refused.value) return;
    await send(input);
    done.value = status();
    draft.value = {};
    assets.value = {};
  } catch (error_) {
    await failed(error_);
  } finally {
    busy.value = false;
  }
}
onMounted(() => {
  modal.open();
  void load();
});
</script>

<template>
  <Modal class="w-[540px] max-w-full" :title="title">
    <OsNotice v-if="done" kind="good" role="status">{{ t(done) }}</OsNotice>
    <PersonnelState
      v-else
      :state="current ? 'ready' : error ? 'failed' : 'loading'"
      :message="error && t(error)"
      @retry="load(conflict)"
    >
      <template v-if="current">
        <OsNotice v-if="current.pending && !unknown">
          {{ t(current.missing ? 'missingCard' : 'pending') }}
        </OsNotice>
        <div v-else class="roster-look space-y-4">
          <a-tabs
            v-if="choices.length > 1"
            :active-key="field"
            @change="choose"
          >
            <a-tab-pane
              v-for="option in choices"
              :key="option"
              :disabled="busy || conflict || unknown"
              :tab="t(option)"
            />
          </a-tabs>
          <!-- 原值只在办理所需范围中展示。 -->
          <p v-if="Object.keys(row.companies ?? {}).length > 1">
            {{ t('affected') }}
            {{ Object.values(row.companies ?? {}).join(' · ') }}
          </p>
          <PersonnelCompare
            v-if="entry === 'identity' || conflict"
            :rows="rows"
            :conflict="conflict"
          />
          <p v-else-if="rows[0]?.before" class="flex flex-wrap gap-x-3">
            <span class="roster-hint">{{ rows[0].label }}</span>
            <strong>{{ rows[0].before }}</strong>
          </p>
          <div :inert="busy || unknown || conflict">
            <Form />
            <div
              v-for="slot in slots"
              :key="field + slot + current.basis"
              class="flex flex-wrap items-center gap-3"
            >
              <PersonnelUpload
                :label="t(slot)"
                :images-only="slot !== 'PROOF'"
                :send="(part) => upload(slot, part)"
                @uploaded="attached(slot, $event)"
              />
              <OsStatus v-if="assets[slot]" kind="good">
                {{ t('uploaded') }}
              </OsStatus>
            </div>
            <Reason />
          </div>
          <p class="roster-hint">{{ t(hint) }}</p>
          <OsNotice v-if="error" kind="bad">
            {{ t(error) }}
            <p v-if="conflict">{{ t('conflict') }}</p>
          </OsNotice>
        </div>
      </template>
    </PersonnelState>
    <template #footer>
      <a-button :disabled="busy" @click="modal.close()">
        {{ $t(done ? 'personnelDetail.close' : 'personnel.cancel') }}
      </a-button>
      <a-button v-if="unknown" type="primary" @click="check">
        {{ t('check') }}
      </a-button>
      <template v-else-if="current && !current.pending && !done">
        <a-button
          v-if="conflict && !reloaded"
          type="primary"
          @click="load(true)"
        >
          {{ $t('personnel.retry') }}
        </a-button>
        <a-button
          v-else-if="conflict"
          type="primary"
          @click="
            conflict = false;
            error = '';
          "
        >
          {{ t('continue') }}
        </a-button>
        <a-button
          v-else
          type="primary"
          :loading="busy"
          :disabled="!!refused"
          @click="submit"
        >
          {{ t(button) }}
        </a-button>
      </template>
    </template>
  </Modal>
</template>
