<script setup lang="ts">
// 编制按实际办理区间逐岗选择，只有列明的劳务岗位可免占。
import type { Draft } from './intent';

import { computed } from 'vue';

import {
  FormItem as AFormItem,
  Radio as ARadio,
  RadioGroup as ARadioGroup,
} from 'ant-design-vue';

import { postName } from './directory';
import { t } from './presentation';
import { overlaps } from './rules';

const d = defineModel<Draft>({ required: true }); // 当前办理稿
const perPost = computed(() => d.value.kind === 'RELATION');
const rows = computed(() =>
  overlaps(d.value.employee.posts ?? [], d.value.day),
);
const canExempt = computed(
  () =>
    d.value.employee.fields?.relation === 'LABOR' && d.value.post?.canExempt,
);

// 未选免占的岗位按占用办理。
function exempt(segment: string, occupy: boolean) {
  const current = new Set(d.value.exemptSegments);
  if (occupy) current.delete(segment);
  else current.add(segment);
  d.value.exemptSegments = [...current];
}
</script>

<template>
  <template v-if="perPost && d.relation">
    <div v-for="(post, i) in rows" :key="i" class="mb-2">
      <div>
        {{ postName(post) }} · {{ post.first }} —
        {{ post.last || t('ongoing') }}
      </div>
      <AFormItem required :label="t('occupy')">
        <ARadioGroup
          :value="!d.exemptSegments?.includes(post.segmentNo ?? '')"
          @change="
            post.segmentNo && exempt(post.segmentNo, $event.target.value)
          "
        >
          <ARadio :value="true">{{ t('yes') }}</ARadio>
          <ARadio
            v-if="d.relation === 'LABOR' && post.segmentNo"
            :value="false"
          >
            {{ t('no') }}
          </ARadio>
        </ARadioGroup>
      </AFormItem>
    </div>
  </template>
  <!-- 只在选择岗位后显示该岗位获准的占用选项。 -->
  <AFormItem v-else-if="d.post" required :label="t('occupy')">
    <ARadioGroup v-model:value="d.occupy">
      <ARadio :value="true">{{ t('yes') }}</ARadio>
      <ARadio v-if="canExempt" :value="false">{{ t('no') }}</ARadio>
    </ARadioGroup>
    <div v-if="d.post.free !== undefined" class="text-muted-foreground">
      {{ t('available', { count: d.post.free }) }}
    </div>
  </AFormItem>
  <AFormItem
    v-if="d.exemptSegments?.length || d.occupy === false"
    required
    :label="t('exemptReason')"
  >
    <a-textarea v-model:value="d.exemptReason" :maxlength="500" :rows="2" />
  </AFormItem>
</template>
