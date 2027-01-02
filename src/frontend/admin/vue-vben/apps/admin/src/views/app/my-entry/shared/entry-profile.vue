<script setup lang="ts">
// 资料和银行卡按同一份授权投影展示，可在确认页收成只读对照表。
import type { EntryData } from './fields';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { OsCard, OsFacts, OsIcon } from '#/components/os';

import { text } from '../words';
import { entryFields } from './fields';
import { entryLabel, entryValue } from './labels';

const props = defineProps<{
  data: EntryData; // 草稿和开放字段
  errors?: string[]; // 定位必填项
  mistakes?: Record<string, string>; // 哪里填得不对、怎么改
  original?: Record<string, string>; // 退回时保留原值
  summary?: boolean; // 确认页仅展示
}>();
defineEmits<{ change: [key: string, value: string] }>();
const rows = computed(() => entryFields(props.data));
// 无可见项的整个分区不渲染。
const sections = computed(() =>
  ['personal', 'bank']
    .map((group) => ({
      group,
      fields: rows.value.filter((row) => row.group === group),
    }))
    .filter((section) => section.fields.length),
);
const documents = computed(() =>
  ['CN_ID', 'PASSPORT', 'OTHER'].map((value) => ({
    value,
    label: entryLabel(value),
  })),
);
const facts = computed(() =>
  rows.value.map((row) => ({
    key: row.key,
    label: entryLabel(row.key),
    value: entryValue(row.key, row.value),
  })),
);

// 填错的说清怎么改，没填的只说还没填。
function problem(key: string) {
  const mistake = props.mistakes?.[key];
  if (mistake) return mistake;
  return props.errors?.includes(key)
    ? text('blank', { name: entryLabel(key) })
    : '';
}

// 居民身份证号码几乎全是数字，护照等证件有字母。
const resident = computed(() => props.data.values['identity.kind'] === 'CN_ID');

// 手机上按内容给出数字键盘，号码仍按文本保存。
function keyboard(key: string) {
  if (key === 'phone') return 'tel';
  const digits =
    key === 'bank.number' || (key === 'identity.number' && resident.value);
  return digits ? 'numeric' : undefined;
}

// 数字键盘上没有 X，前 17 位填好后给一个按钮补上。
function lacksX(key: string, value = '') {
  const identity = key === 'identity.number' && resident.value;
  return identity && /^\d{17}$/.test(value);
}
</script>

<template>
  <OsCard v-if="summary && rows.length > 0" :title="$t('myEntry.personalBank')">
    <template #extra><slot name="extra"></slot></template>
    <OsFacts class="entry-profile-facts" :rows="facts" />
  </OsCard>
  <template v-else-if="!summary">
    <OsCard
      v-for="{ group, fields } in sections"
      :key="group"
      :title="entryLabel(group)"
    >
      <p v-if="fields.some((row) => row.editable)" class="entry-profile-note">
        {{ entryLabel(group, 'Note') }}
      </p>
      <!-- 证件和卡号均为文本，保留前导零。 -->
      <div class="entry-profile-grid">
        <div
          v-for="row in fields"
          :key="row.key"
          :data-entry="row.key"
          class="entry-profile-field"
        >
          <label :for="`entry-${row.key}`">{{ entryLabel(row.key) }}</label>
          <p v-if="data.reasons?.[row.key]" class="entry-profile-reason">
            {{ $t('myEntry.returnReason') }} · {{ data.reasons[row.key] }}
          </p>
          <p
            v-if="original?.[row.key] && row.editable"
            class="entry-profile-note"
          >
            {{ $t('myEntry.previous') }} ·
            {{ entryValue(row.key, original[row.key]) }}
          </p>
          <!-- 不能改的只显示内容，证件类型用选项，其余用输入框。 -->
          <div v-if="!row.editable" class="entry-profile-kept">
            {{ entryValue(row.key, row.value) || $t('os.none') }}
          </div>
          <a-select
            v-else-if="row.key === 'identity.kind'"
            :id="`entry-${row.key}`"
            :aria-describedby="`hint-${row.key}`"
            :aria-invalid="problem(row.key) ? 'true' : undefined"
            class="w-full"
            :options="documents"
            :value="row.value || undefined"
            :status="problem(row.key) ? 'error' : undefined"
            @change="(value: string) => $emit('change', row.key, value)"
          />
          <!-- 号码按文本保存，开头的 0 不会丢。 -->
          <a-input
            v-else
            :id="`entry-${row.key}`"
            :aria-describedby="`hint-${row.key}`"
            :aria-invalid="problem(row.key) ? 'true' : undefined"
            autocomplete="off"
            :inputmode="keyboard(row.key)"
            :value="row.value"
            :status="problem(row.key) ? 'error' : undefined"
            aria-required="true"
            @update:value="(value: string) => $emit('change', row.key, value)"
          />
          <a-button
            v-if="row.editable && lacksX(row.key, row.value)"
            class="entry-profile-x"
            data-testid="identity-x"
            @click="$emit('change', row.key, `${row.value}X`)"
          >
            {{ text('endsWithX') }}
          </a-button>
          <!-- 出错说明和填写说明都跟着这一项，读屏进入输入框时一起读出。 -->
          <div v-if="row.editable" :id="`hint-${row.key}`">
            <p v-if="problem(row.key)" class="entry-profile-bad">
              <OsIcon name="bad" small />{{ problem(row.key) }}
            </p>
            <p v-if="row.key !== 'bank.name'" class="entry-profile-note">
              {{ entryLabel(row.key, 'Help') }}
            </p>
          </div>
        </div>
        <div
          v-if="group === 'bank' && data.values.name"
          class="entry-profile-field"
        >
          <span class="entry-profile-label">{{ $t('myEntry.holder') }}</span>
          <div class="entry-profile-kept">{{ data.values.name }}</div>
          <p class="entry-profile-note">{{ $t('myEntry.sameName') }}</p>
        </div>
      </div>
    </OsCard>
  </template>
</template>

<style scoped>
/* 手机一列，电脑两列，放得下才排三列。 */
.entry-profile-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 300px), 1fr));
  gap: var(--os-s4) var(--os-s5);
  padding: var(--os-s2) 0;
}

.entry-profile-field {
  display: flex;
  flex-direction: column;
  gap: var(--os-s1);
  min-width: 0;

  /* 跳过来时不被页头和底部按钮盖住。 */
  scroll-margin: 96px 0 120px;
}

.entry-profile-field > label,
.entry-profile-label {
  font-weight: var(--os-w-medium);
}

/* 说明和出错提示用小字，长内容自动换行。 */
.entry-profile-field p {
  margin: 0;
  font-size: var(--os-t-sm);
  overflow-wrap: anywhere;
}

/* 电脑键盘本来就有 X，只在手机上显示。 */
.entry-profile-x {
  align-self: flex-start;

  @media (width >= 761px) {
    display: none;
  }
}

.entry-profile-note {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.entry-profile-field .entry-profile-reason {
  color: var(--os-bad);
  white-space: pre-wrap;
}

.entry-profile-field .entry-profile-bad {
  display: flex;
  gap: var(--os-s1);
  align-items: flex-start;
  color: var(--os-bad);
}

.entry-profile-bad svg {
  margin-top: 3px;
}

.entry-profile-kept {
  min-height: 32px;
  overflow-wrap: anywhere;
}

/* 太宽时名称和内容离得远，不好对着看。 */
.entry-profile-facts {
  max-width: 640px;
}
</style>
