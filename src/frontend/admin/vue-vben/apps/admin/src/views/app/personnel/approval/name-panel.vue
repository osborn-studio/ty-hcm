<script setup lang="ts">
// 同名核对只读本次派发的一个候选及获准原件。
import type { Ticket } from './desk';
import type { NameTask, ResultEvents, Review } from './reviews';

import { computed, onMounted, ref, shallowRef } from 'vue';

import { personnelMessage, usePersonnel } from '#/api';

import { PersonnelPhoto, PersonnelState } from '../shared';
import Fields from './fields.vue';
import { t } from './labels';
import ReviewActions from './review-actions.vue';
import { nameDecision, nameFields } from './reviews';

const props = defineProps<{ row: Ticket }>();
const emit = defineEmits<ResultEvents>();
const { approval } = usePersonnel();
const task = shallowRef<NameTask>();
const error = ref('');
const verdict = ref('');
const note = ref('');
const seen = ref(new Set<string>()); // 本次实际绘制的证件
const candidate = computed(() =>
  task.value?.candidates?.find(
    (item) => item.candidateId === task.value?.candidateId,
  ),
);
const photos = computed(
  () =>
    task.value?.originals?.filter((item) => item.assetId && item.edition) ?? [],
);
const ready = computed(() =>
  Boolean(
    note.value.trim() &&
      verdict.value &&
      candidate.value &&
      (verdict.value === 'SUPPLEMENT' ||
        photos.value.every((item) => seen.value.has(String(item.assetId)))),
  ),
);

// 取当前候选，不将人员定位显示为工号。
async function load() {
  try {
    task.value = await approval.GetNameTask({ reviewId: props.row.resultRef });
  } catch (error_) {
    error.value = personnelMessage(error_);
  }
}
onMounted(load);

// 详情已记录打开，按当前候选逐件读取。
function read(assetId?: string) {
  return approval.ReadNameOriginal({
    reviewId: task.value?.reviewId,
    candidateId: task.value?.candidateId,
    assetId,
  });
}

// 同名没有额外回执接口，成功绘制之后才能确认看过。
async function shown(assetId?: string) {
  if (assetId) seen.value.add(assetId);
}

// 同一候选仅提交一个核对结论。
async function submit({ action, reason, requestId }: Review) {
  const input = nameDecision(task.value ?? {}, action, reason ?? '');
  return approval.DecideNameTask({ ...input, requestId });
}

// 已消失的待办不能用来证明成功。
async function lookup(input: Review) {
  const reply = await approval.ListNameTasks({});
  return (
    reply.items?.some(
      (item) =>
        item.reviewId === task.value?.reviewId && item.verdict === input.action,
    ) ?? false
  );
}
</script>

<template>
  <PersonnelState
    :state="task ? 'ready' : error ? 'failed' : 'loading'"
    :message="error"
    @retry="load"
  >
    <template v-if="task">
      <h3 class="font-semibold">{{ t('sameQuestion') }}</h3>
      <div class="grid grid-cols-2 gap-4">
        <Fields
          title="newEmployee"
          :values="{
            ...nameFields(task.subjectFields),
            subjectPhotoState: task.roster?.subjectPhotoState,
          }"
        />
        <Fields
          title="candidate"
          :values="{
            employeeName: candidate?.displayName,
            ...nameFields(task.candidateFields),
            candidatePhotoState: task.roster?.candidatePhotoState,
          }"
        />
      </div>
      <Fields
        v-for="(job, i) in task.roster?.history"
        :key="i"
        :values="{ first: job.validFrom, last: job.validUntil }"
      />
      <Fields
        :values="{
          comparison: task.roster?.comparison,
          supplementReason: task.supplementReason,
        }"
      />
      <!-- 仅按明确定位读原件，已清除状态由服务端说明。 -->
      <div v-if="photos.length > 0" class="grid grid-cols-2 gap-4">
        <PersonnelPhoto
          v-for="photo in photos"
          :key="photo.assetId"
          inline
          :label="`${t(photo.candidate ? 'candidate' : 'newEmployee')} · ${t(
            photo.category ?? 'ID_INFO',
          )}`"
          :read="() => read(photo.assetId)"
          :shown="() => shown(photo.assetId)"
        />
      </div>
      <a-alert
        v-if="task.documentRequired"
        type="warning"
        :message="t('needDocument')"
      />
      <a-radio-group
        v-model:value="verdict"
        :options="
          ['DIFFERENT', 'SAME', 'SUPPLEMENT'].map((value) => ({
            value,
            label: t(value),
          }))
        "
      />
      <a-textarea
        v-model:value="note"
        :maxlength="500"
        :placeholder="t('explain')"
        :rows="3"
      />
      <ReviewActions
        v-if="row.actions?.includes('REVIEW_NAME')"
        :action="verdict || 'check'"
        :note="note"
        :ready="ready"
        :lookup="lookup"
        :submit="submit"
        no-return
        @done="emit('done')"
        @conflict="emit('conflict')"
        @locked="emit('locked', $event)"
      />
    </template>
  </PersonnelState>
</template>
