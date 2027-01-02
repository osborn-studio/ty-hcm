<script setup lang="ts">
// 核准分两步：先填写核准件和依据，再核对完整范围。依据决定离职时的结果，不替核准人预选。
import type { HoldView, HoldWork } from './hold-view';

import type { GrantHoldDecision } from '#/api/composables/grant-holds';

import { computed, ref, watch } from 'vue';

import { useI18n } from '@vben/locales';

import {
  Button,
  Checkbox,
  CheckboxGroup,
  Input,
  Radio,
  RadioGroup,
} from 'ant-design-vue';

import { OsFacts, OsNotice } from '#/components/os';

import { messages } from './hold-messages';
import HoldScope from './hold-scope.vue';

const props = defineProps<{
  busy: boolean; // 正在提交
  issue: string; // 上次提交的结果
  row: HoldView; // 待核准的申请
}>();
const emit = defineEmits<{
  back: []; // 返回清单
  submit: [decision: GrantHoldDecision]; // 提交或按原请求重试
}>();
const { t } = useI18n({ messages, useScope: 'local' });
// 与服务端的核准件格式相同，先在本页拦下明显的错误。
const PROOF = /^[\dA-Za-z][\w.:/-]{0,127}$/u;
const proof = ref('');
const basis = ref<'' | 'independent' | 'work'>('');
// 按清单位置勾选，雇佣编号只在提交时取用，不写进页面。
const picked = ref<number[]>([]);
const reviewing = ref(false);
const problem = ref('');

// 只有能辨认公司的工作才能选。
function selectable(job: HoldWork) {
  return !!job.name && !job.same;
}
const usable = computed(() => props.row.jobs.some((v) => selectable(v)));
const chosen = computed(() =>
  props.row.jobs.filter((v, n) => selectable(v) && picked.value.includes(n)),
);
// 缺少公司名称或重名时写明原因，不显示雇佣编号。
function jobLabel(job: HoldWork) {
  if (!job.name) return t('unnamed');
  return job.same ? `${job.name} · ${t('sameName')}` : job.name;
}

// 填过任何一项都算有内容，离开前由抽屉先问。
defineExpose({
  dirty: computed(
    () => !!proof.value.trim() || !!basis.value || picked.value.length > 0,
  ),
});

// 核对页要重复写明的两项，依据后面写离职时的结果。
const facts = computed(() => [
  { key: 'proof', label: t('proof'), value: proof.value.trim() },
  { key: 'basis', label: t('basis') },
]);

// 依次检查编号、依据和工作，返回第一个问题。
function check() {
  if (!PROOF.test(proof.value.trim())) return 'proofIssue';
  if (!basis.value) return 'basisIssue';
  return basis.value === 'work' && chosen.value.length === 0 ? 'jobsIssue' : '';
}
function next() {
  problem.value = check();
  reviewing.value = !problem.value;
}

// 两种依据只提交其中一种，改选后不带上另一种已填的内容。
function confirm() {
  const work = basis.value === 'work';
  emit('submit', {
    id: props.row.id,
    independent: work ? undefined : true,
    jobs: work ? chosen.value.map((v) => v.id) : undefined,
    proof: proof.value.trim(),
    userId: props.row.userId,
  });
}

// 填写被服务端拒绝时回到填写页，保留已填内容。
watch(
  () => props.issue,
  (issue) => {
    if (issue === 'invalid') reviewing.value = false;
  },
);
</script>
<template>
  <!-- 第一步：填写核准件编号并选择依据。 -->
  <section v-if="!reviewing" data-testid="hold-approval" class="access-block">
    <h3>{{ t('fill') }}</h3>
    <div class="access-box"><HoldScope :row="row" /></div>
    <!-- 核准件编号，格式说明一直显示在输入框下方。 -->
    <label class="access-field hold-gap">
      <span>{{ t('proof') }}</span>
      <Input
        v-model:value="proof"
        data-testid="hold-proof"
        autocomplete="off"
        :maxlength="128"
      />
      <span class="access-hint">{{ t('proofHint') }}</span>
    </label>
    <!-- 两种依据初始都不选，各自写明离职时的结果。 -->
    <div class="access-field hold-gap">
      <span>{{ t('basis') }}</span>
      <RadioGroup
        v-model:value="basis"
        class="hold-choices"
        :aria-label="t('basis')"
      >
        <Radio value="independent" data-testid="hold-independent">
          {{ t('independent') }}
          <span class="access-hint">{{ t('independentNote') }}</span>
        </Radio>
        <Radio value="work" data-testid="hold-work" :disabled="!usable">
          {{ t('work') }}
          <span class="access-hint">{{ t('workNote') }}</span>
        </Radio>
      </RadioGroup>
      <!-- 没有在职工作时说明原因，不能选择这一项。 -->
      <p v-if="row.jobs.length === 0" class="access-hint">{{ t('noJobs') }}</p>
      <template v-else-if="basis === 'work' || !usable">
        <!-- 可多选，只显示公司名称。 -->
        <span class="hold-jobs">{{ t('jobs') }}</span>
        <CheckboxGroup
          v-model:value="picked"
          class="hold-choices"
          :aria-label="t('jobs')"
        >
          <Checkbox
            v-for="(job, n) in row.jobs"
            :key="job.id"
            :value="n"
            :disabled="!selectable(job)"
            :data-testid="`hold-job-${n}`"
          >
            {{ jobLabel(job) }}
          </Checkbox>
        </CheckboxGroup>
      </template>
    </div>
    <!-- 缺少内容时说明原因，留在本页。 -->
    <OsNotice
      v-if="problem"
      class="hold-gap"
      data-testid="hold-problem"
      kind="bad"
    >
      {{ t(problem) }}
    </OsNotice>
    <slot></slot>
    <footer class="access-actions">
      <Button data-testid="hold-back" @click="emit('back')">
        {{ t('back') }}
      </Button>
      <Button data-testid="hold-next" type="primary" @click="next">
        {{ t('next') }}
      </Button>
    </footer>
  </section>
  <!-- 第二步：核对完整范围和离职时的结果，确认前不提交。 -->
  <section v-else data-testid="hold-review" class="access-block">
    <h3>{{ t('check') }}</h3>
    <OsNotice>{{ t('checkNote') }}</OsNotice>
    <!-- 此人已有该角色时，核准会替换原来的范围。 -->
    <OsNotice v-if="row.replaces" class="hold-gap" kind="warn">
      {{ t('replaces') }}
    </OsNotice>
    <div class="access-box hold-gap"><HoldScope :row="row" /></div>
    <OsFacts :rows="facts" class="hold-gap">
      <template #basis>
        <template v-if="basis === 'work'">
          {{ t('work') + t('colon')
          }}{{ chosen.map((v) => v.name).join(t('comma')) }}
        </template>
        <template v-else>{{ t('independent') }}</template>
        <span class="access-hint hold-note">
          {{ t(basis === 'work' ? 'workNote' : 'independentNote') }}
        </span>
      </template>
    </OsFacts>
    <slot></slot>
    <footer class="access-actions">
      <!-- 没有收到结果时只能按原请求重试，不能改成另一份核准。 -->
      <Button
        data-testid="hold-back"
        :disabled="busy || issue === 'retry'"
        @click="reviewing = false"
      >
        {{ t('back') }}
      </Button>
      <Button
        data-testid="hold-confirm"
        type="primary"
        :loading="busy"
        @click="confirm"
      >
        {{ t(issue === 'retry' ? 'retryButton' : 'confirmApprove') }}
      </Button>
    </footer>
  </section>
</template>
<style scoped src="./access.css"></style>
<style scoped>
.hold-gap {
  margin-top: var(--os-s4);
}

/* 选项一行一个，整块都能点，手机上也好按。 */
.hold-choices {
  display: grid;
  gap: var(--os-s2);
}

.hold-choices :deep(label) {
  display: flex;
  align-items: flex-start;
  min-height: var(--os-ctl);
  padding: var(--os-s2) var(--os-s3);
  margin: 0;
  overflow-wrap: anywhere;
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);

  &:has(:checked) {
    background: var(--os-selected);
    border-color: var(--os-action);
  }
}

.hold-choices .access-hint,
.hold-note {
  display: block;
}

.hold-jobs {
  margin-top: var(--os-s2);
}
</style>
