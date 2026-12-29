<script setup lang="ts">
// 原件、识别、填写三方对照，补交后仅允许核验当前待办项。
import type { Decision, Drafts, Evidence, Item, View } from './decision';

import { computed, ref, shallowRef } from 'vue';

import {
  Modal as AModal,
  Radio as ARadio,
  RadioGroup as ARadioGroup,
} from 'ant-design-vue';

import { classify, eligible, needsNote, returnEligible } from './decision';
import {
  advice,
  comparison,
  entered,
  field,
  label,
  placeholder,
  verificationTime,
} from './display';

const props = defineProps<{
  busy?: boolean; // 受理期间锁住输入
  draft: Drafts; // 由抽屉持有，保存失败仍在
  seen: Evidence; // 原件展示回执
  view: Partial<View>; // 本次核验投影
}>();
const emit = defineEmits<{ retry: [row: Item] }>();
const rows = computed(() => classify(props.view.items));
// 行内复用本次核验草稿，保留原始编号文字。
function project(item: Item) {
  const key = item.item ?? '';
  return {
    key,
    item,
    data: props.draft[key] ?? {},
    value: entered(key, props.view),
    ...comparison(item, props.view),
  };
}
const pending = computed(() => rows.value.pending.map((row) => project(row)));
const passed = computed(() => rows.value.passed.map((row) => project(row)));

// 只有返回了上次原因或核验人时才显示相应的列。
const supplement = computed(() =>
  pending.value.some((row) => row.item.previousReason),
);
const reviewers = computed(() => passed.value.some((row) => row.item.reviewer));
const manual = computed(() => Boolean(props.view.recognitionMessage));
const headers = computed(() => {
  const normal = props.view.mode === 'PROXY' ? 'proxyEntered' : 'entered';
  const start = supplement.value ? ['changed', 'after'] : ['item', normal];
  const reason = supplement.value ? ['previousReason'] : [];
  const details = manual.value ? ['manualSource'] : [];
  return [
    ...start,
    'recognized',
    'compare',
    ...details,
    ...reason,
    'decision',
    'note',
  ];
});
// 有整单退回动作且至少一项允许退回时才显示操作列。
const returnColumn = computed(
  () =>
    props.view.actions?.includes('RETURN_FIELDS') &&
    passed.value.some((row) => row.item.canReturn),
);
const passedHeaders = computed(() => [
  'item',
  'content',
  'compare',
  ...(reviewers.value ? ['reviewer'] : []),
  'reviewedAt',
  ...(returnColumn.value ? ['note'] : []),
]);

// 改为退回时不把内部说明带给员工。
function choose(data: Decision, value: Decision['choice']) {
  if (data.choice !== value) data.note = '';
  data.choice = value;
}

// 识别有疑问仍通过时，先对照两侧内容并确认人工依据。
const override = shallowRef<ReturnType<typeof project>>();
const note = ref('');
function select(row: ReturnType<typeof project>, choice: Decision['choice']) {
  if (choice === 'pass' && advice(row.item, row.data)) {
    note.value = row.data.choice === 'pass' ? (row.data.note ?? '') : '';
    override.value = row;
    return;
  }
  choose(row.data, choice);
}

// 说明不能为空，弹窗取消不改变原核验稿。
function confirm() {
  const row = override.value;
  if (!row || !note.value.trim() || !eligible(row.item, row.data, props.seen))
    return;
  choose(row.data, 'pass');
  row.data.note = note.value.trim();
  override.value = undefined;
  note.value = '';
}

// 已确认他人卡只可退回。
function owner(row: ReturnType<typeof project>, value: Decision['owner']) {
  const data = row.data;
  data.owner = value;
  if (value === 'other')
    choose(data, row.item.canReturn ? 'return' : undefined);
}
</script>
<template>
  <section
    v-if="pending.length > 0"
    class="bg-card overflow-x-auto rounded-md p-5"
  >
    <h3 class="mb-4 font-semibold">
      {{
        supplement
          ? label('supplement', { count: pending.length })
          : label('verify')
      }}
      <small class="text-muted-foreground ml-3 font-normal">{{
        label('intro')
      }}</small>
    </h3>
    <table class="w-full min-w-[960px] text-left text-sm">
      <thead class="bg-muted/50">
        <tr>
          <th v-for="header in headers" :key="header" class="p-2">
            {{ label(header) }}
          </th>
        </tr>
      </thead>
      <tbody class="divide-border divide-y">
        <tr v-for="row in pending" :key="row.key" class="[&>td]:p-2">
          <th scope="row" class="whitespace-nowrap p-2 font-medium">
            {{ field(row.key) }}
          </th>
          <td class="max-w-56 break-all">{{ row.value }}</td>
          <td
            class="max-w-56 break-all"
            :class="{ 'text-destructive': row.color === 'red' }"
          >
            {{ manual ? row.recognized || label('noReading') : row.reading }}
          </td>
          <td>
            <a-tag :color="row.color">{{ row.text }}</a-tag>
            <a-button
              v-if="
                view.actions?.includes('RETRY_RECOGNITION') &&
                ['MANUAL', 'UNAVAILABLE'].includes(
                  row.item.recognitionHint ?? '',
                )
              "
              type="link"
              size="small"
              :disabled="busy"
              @click="emit('retry', row.item)"
            >
              {{ label('retryRecognition') }}
            </a-button>
          </td>
          <td v-if="manual">{{ row.source }}</td>
          <td v-if="supplement" class="max-w-48 break-words">
            {{ row.item.previousReason }}
          </td>
          <!-- 持卡人以人工判断为准，过期核对以入职日为准。 -->
          <td class="min-w-44">
            <ARadioGroup
              v-if="row.key === 'bank.holder'"
              :disabled="busy"
              :value="row.data.owner"
              @update:value="owner(row, $event)"
            >
              <ARadio value="self">
                {{
                  label(
                    row.item.recognitionHint === 'DIFFERENCE'
                      ? 'ownerMisread'
                      : 'ownerSelf',
                  )
                }}
              </ARadio>
              <ARadio value="other">{{ label('ownerOther') }}</ARadio>
            </ARadioGroup>
            <div v-if="row.key === 'identity.expiry'">
              {{ label('onDate') }} {{ view.arrangement?.date }}
              <ARadioGroup v-model:value="row.data.expired" :disabled="busy">
                <ARadio :value="false">{{ label('valid') }}</ARadio>
                <ARadio :value="true">{{ label('expired') }}</ARadio>
              </ARadioGroup>
            </div>
            <ARadioGroup
              :value="row.data.choice"
              :disabled="busy"
              @update:value="select(row, $event)"
            >
              <ARadio
                value="pass"
                :disabled="busy || !eligible(row.item, row.data, seen)"
              >
                {{ label('pass') }}
              </ARadio>
              <ARadio
                v-if="row.item.canReturn"
                value="return"
                :disabled="busy || !returnEligible(row.item, seen)"
              >
                {{ label('return') }}
              </ARadio>
            </ARadioGroup>
            <div
              v-if="!eligible(row.item, {}, seen)"
              class="text-xs text-orange-600"
            >
              {{ label('photoRequired') }}
            </div>
          </td>
          <td class="min-w-52">
            <div
              v-if="advice(row.item, row.data)"
              class="text-muted-foreground mb-1 text-xs"
            >
              {{ advice(row.item, row.data) }}
            </div>
            <a-input
              v-if="row.data.choice && needsNote(row.item, row.data, seen)"
              v-model:value="row.data.note"
              :disabled="busy"
              :maxlength="500"
              :placeholder="placeholder(row.item, row.data)"
              :aria-label="placeholder(row.item, row.data)"
            />
          </td>
        </tr>
      </tbody>
    </table>
  </section>
  <AModal
    v-if="override"
    :open="true"
    :title="label('stillPass', { item: field(override.key) })"
    :ok-text="label('passAnyway')"
    :cancel-text="label('goBack')"
    :ok-button-props="{ disabled: !note.trim() }"
    @ok="confirm"
    @cancel="override = undefined"
  >
    <p>{{ advice(override.item, override.data) }}</p>
    <dl class="bg-muted grid grid-cols-[8rem_1fr] gap-2 rounded-md p-3">
      <template v-if="override.value">
        <dt>
          {{ label(view.mode === 'PROXY' ? 'proxyEntered' : 'entered') }}
        </dt>
        <dd class="m-0 break-all">{{ override.value }}</dd>
      </template>
      <dt>{{ label('recognized') }}</dt>
      <dd class="m-0 break-all">{{ override.recognized || override.text }}</dd>
      <template
        v-if="override.key === 'identity.expiry' && view.arrangement?.date"
      >
        <dt>{{ label('date') }}</dt>
        <dd class="m-0">{{ view.arrangement.date }}</dd>
      </template>
    </dl>
    <div class="my-2">{{ label('reason') }}</div>
    <a-input
      v-model:value="note"
      :maxlength="500"
      :aria-label="label('reason')"
      :placeholder="placeholder(override.item, override.data)"
    />
    <small class="text-muted-foreground">{{ label('kept') }}</small>
  </AModal>
  <!-- 已通过项保留原结论和时间，沿用项仅可按授权退回。 -->
  <section
    v-if="passed.length > 0"
    class="bg-card overflow-x-auto rounded-md p-5"
  >
    <h3 class="mb-4 font-semibold">{{ label('passed') }}</h3>
    <table class="w-full text-left">
      <thead class="bg-muted/50">
        <tr>
          <th v-for="header in passedHeaders" :key="header" class="p-2">
            {{ label(header) }}
          </th>
        </tr>
      </thead>
      <tbody class="divide-border divide-y">
        <tr v-for="row in passed" :key="row.key" class="[&>td]:p-2">
          <th scope="row" class="p-2 font-medium">{{ field(row.key) }}</th>
          <td>{{ row.value }} {{ row.item.explanation }}</td>
          <td>{{ row.text }}</td>
          <td v-if="reviewers">{{ row.item.reviewer }}</td>
          <td>{{ verificationTime(row.item.decidedAt, view.zone) }}</td>
          <td v-if="returnColumn" class="min-w-52">
            <template v-if="row.item.canReturn">
              <label class="inline-flex items-center gap-2">
                <input
                  type="checkbox"
                  :checked="row.data.choice === 'return'"
                  :disabled="busy || !returnEligible(row.item, seen)"
                  @change="
                    choose(row.data, row.data.choice ? undefined : 'return')
                  "
                />
                {{ label('return') }}
              </label>
              <div
                v-if="!returnEligible(row.item, seen)"
                class="text-xs text-orange-600"
              >
                {{ label('photoRequired') }}
              </div>
              <a-input
                v-if="row.data.choice === 'return'"
                v-model:value="row.data.note"
                :disabled="busy"
                :maxlength="500"
                :aria-label="label('note')"
                :placeholder="label('note')"
              />
            </template>
          </td>
        </tr>
      </tbody>
    </table>
  </section>
</template>
