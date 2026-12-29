<script setup lang="ts">
// 详情内办理，关闭即释放草稿和上传引用。
import type { MaterialPart } from '#/api';
import type { DailyRow } from '../roster-daily';
import type { Assets, Draft, Entry, Field } from './change';
import type { Current } from './flow';

import { computed, onMounted, ref, shallowRef } from 'vue';
import { useVbenModal } from '@vben/common-ui';
import { $t } from '@vben/locales';
import { useVbenForm } from '#/adapter/form';
import { personnelCommand, personnelFailure, usePersonnel } from '#/api';
import { PersonnelCompare, PersonnelState, PersonnelUpload } from '../shared';
import {
  cardDigits,
  changeInput,
  fieldsFor,
  materialSlots,
  profileIssue,
} from './change';
import { loadBasis, materialInput, saveChange } from './flow';
import { documentName, label as t, reasonSchema, schemaFor } from './form';

const props = defineProps<{
  row: DailyRow; // 当前获权工作
  today?: string; // 业务日期
  entry: Entry; // 修改入口
  read: () => Promise<DailyRow>; // 原工作重读
}>();
const emit = defineEmits<{ close: []; refresh: [] }>();
const { roster } = usePersonnel();
const choices = fieldsFor(props.row.actions ?? [], props.entry); // 可申请资料
const preferred =
  props.row.fields?.['identity.missing'] === 'true' && choices.includes('ID');
const field = ref<Field>(preferred ? 'ID' : choices[0]!); // 先处理补证
const current = shallowRef<Current>(); // 当前范围和原值
const draft = ref<Draft>({}); // 只在窗口内保留
const busy = ref(false); // 点击锁
const error = ref(''); // 安全提示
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
const hint = computed(() =>
  current.value?.missing
    ? field.value === 'CARD'
      ? 'missingCard'
      : 'missingId'
    : `${props.entry}Hint`,
);
const button = computed(() =>
  field.value === 'CARD'
    ? 'verify'
    : field.value === 'PHONE'
      ? 'save'
      : 'submit',
);
const [Modal, modal] = useVbenModal({
  onBeforeClose: () => !busy.value,
  onOpenChange(open) {
    if (open) return;
    if (done.value || unknown.value) emit('refresh');
    else emit('close');
  },
});
// 获得依据后挂载控件，切换姓名和证件时重新构建。
const [Form, form] = useVbenForm({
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
  schema: reasonSchema(),
  showDefaultActions: false,
  wrapperClass: 'grid-cols-1',
});

// 改证件种类后须选择相符的资料页。
function sync(values: Draft) {
  if (values.kind && draft.value.kind && draft.value.kind !== values.kind)
    assets.value = {};
  draft.value = { ...draft.value, ...values };
}

// 资料变动后原件不得自动套用。
async function load(latest = false) {
  reloaded.value = false;
  try {
    const row = latest ? await props.read() : props.row;
    if (!fieldsFor(row.actions ?? [], props.entry).includes(field.value))
      return deny();
    const target = await loadBasis(roster, row, field.value, props.today);
    if (target.basis !== current.value?.basis) assets.value = {};
    current.value = target;
    reloaded.value = latest;
    error.value = latest ? 'changed' : '';
    if (!latest) draft.value = { kind: target.kind || 'CN_ID' };
  } catch (cause) {
    error.value = issue(cause);
    if (error.value === 'transfer') deny();
  }
}

// 限于当前人和动作的安全提示。
function issue(cause: unknown) {
  const code = personnelFailure(cause);
  return profileIssue({ code: typeof code === 'number' ? code : undefined });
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
  field.value = next;
  current.value = undefined;
  await form.resetForm();
  await reason.resetForm();
  form.setState({
    schema: schemaFor(next, {
      today: props.today,
      missing: !!preferred,
      kind: props.row.fields?.['identity.kind'],
    }),
  });
  await load();
  busy.value = false;
}

// 替换材料时立即使上一张失效。
async function upload(category: string, part: MaterialPart) {
  const id = `${field.value}/${category}`;
  delete assets.value[category];
  const slot = { field: field.value, category, edition: versions.get(id) };
  return roster.UploadProfileMaterial(
    materialInput(current.value!, slot, part),
  );
}

// 仅接收归单后的定位，不保留文件或原名。
function attached(category: string, receipt: unknown) {
  const { assetId, assetEdition } = receipt as Assets[string];
  if (!assetId || !assetEdition) return;
  versions.set(`${field.value}/${category}`, assetEdition);
  assets.value[category] = { assetId, assetEdition };
}

// 展示获权现值和本次输入，缺项不恢复旧号。
const rows = computed(() => {
  const prev = current.value;
  if (!prev) return [];
  const item = (key: string, before?: string, after?: string) => ({
    label: t(key),
    before,
    after,
  });
  if (field.value === 'NAME')
    return [item('NAME', prev.name, draft.value.value)];
  if (field.value === 'PHONE')
    return [item('oldPhone', prev.phone, draft.value.phone)];
  if (field.value === 'CARD')
    return [
      item(
        'oldCard',
        prev.missing ? t('missing') : prev.number,
        draft.value.number,
      ),
    ];
  return [
    item(
      'kind',
      prev.kind && documentName(prev.kind),
      documentName(draft.value.kind),
    ),
    item('ID', prev.missing ? t('missing') : prev.identity, draft.value.value),
  ];
});

// 未确认时只重读当前依据，不能用待核状态代替本次提交成功。
async function check() {
  await load(true);
  error.value = current.value?.pending
    ? current.value.missing
      ? 'missingCard'
      : 'pending'
    : 'unknown';
}

type Request = NonNullable<ReturnType<typeof changeInput>>;
const send = personnelCommand<Request, { state?: string }>(
  (input) => saveChange(roster, input),
  async () => ({ done: false }),
);

// 立即读取最新输入，避免表单防抖遗漏最后修改。
async function collect() {
  if (!(await form.validate()).valid || !(await reason.validate()).valid)
    return;
  sync({ ...(await form.getValues()), ...(await reason.getValues()) });
  const input = changeInput(
    field.value,
    current.value!,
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
  if (code !== 409) return;
  conflict.value = true;
  await load(true);
}

// 返回进度，禁止将换卡申请直接显示为在用卡。
async function submit() {
  if (
    busy.value ||
    !current.value ||
    current.value.pending ||
    conflict.value ||
    unknown.value
  )
    return;
  busy.value = true;
  try {
    const input = await collect();
    if (!input) return;
    await send(input);
    done.value =
      field.value === 'PHONE'
        ? 'saved'
        : field.value === 'CARD'
          ? current.value.missing
            ? 'missingCard'
            : 'pending'
          : 'submitted';
    draft.value = {};
    assets.value = {};
  } catch (cause) {
    await failed(cause);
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
    <p v-if="done" role="status">{{ t(done) }}</p>
    <PersonnelState
      v-else
      :state="current ? 'ready' : error ? 'failed' : 'loading'"
      :message="error && t(error)"
      @retry="load(conflict)"
    >
      <template v-if="current">
        <p v-if="current.pending && !unknown">
          {{ t(current.missing ? 'missingCard' : 'pending') }}
        </p>
        <div v-else class="space-y-4">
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
          <p v-else-if="rows[0]?.before" class="pl-6">
            <strong class="mr-3">{{ rows[0].label }}</strong
            >{{ rows[0].before }}
          </p>
          <div :inert="busy || unknown || conflict">
            <Form />
            <div
              v-for="slot in slots"
              :key="field + slot + current.basis"
              class="flex items-start gap-3"
            >
              <PersonnelUpload
                :label="t(slot)"
                :images-only="slot !== 'PROOF'"
                :send="(part) => upload(slot, part)"
                @uploaded="attached(slot, $event)"
              />
              <a-tag v-if="assets[slot]" color="green">{{
                t('uploaded')
              }}</a-tag>
            </div>
            <Reason />
          </div>
          <p>{{ t(hint) }}</p>
          <div
            v-if="error"
            role="alert"
            class="rounded-md border border-red-200 bg-red-50 p-3 text-red-800"
          >
            {{ t(error) }}
            <p v-if="conflict && field === 'ID'">{{ t('duplicate') }}</p>
            <p v-else-if="conflict">{{ t('conflict') }}</p>
          </div>
        </div>
      </template>
    </PersonnelState>
    <template #footer>
      <a-button :disabled="busy" @click="modal.close()">{{
        $t(done ? 'personnelDetail.close' : 'personnel.cancel')
      }}</a-button>
      <a-button v-if="unknown" type="primary" @click="check">{{
        t('check')
      }}</a-button>
      <template v-else-if="current && !current.pending && !done">
        <a-button
          v-if="conflict && !reloaded"
          type="primary"
          @click="load(true)"
          >{{ $t('personnel.retry') }}</a-button
        >
        <a-button
          v-else-if="conflict"
          type="primary"
          @click="
            conflict = false;
            error = '';
          "
          >{{ t('continue') }}</a-button
        >
        <a-button v-else type="primary" :loading="busy" @click="submit">{{
          t(button)
        }}</a-button>
      </template>
    </template>
  </Modal>
</template>
