<script setup lang="ts">
import type { screeningservicev1_SubjectRecord } from '#/api';

import { computed } from 'vue';

import {
  subjectCardMetaParts,
  toDisplayText,
} from '../../_shared/subject-info/helpers';

const props = defineProps<{
  loading: boolean;
  notFound: boolean;
  subject?: screeningservicev1_SubjectRecord;
}>();

// 姓名为空时不渲染标题节点。
const subjectName = computed(() => toDisplayText(props.subject?.name));

// 元信息只保留有值字段，再统一拼接分隔符。
const metadataText = computed(() => {
  return props.subject ? subjectCardMetaParts(props.subject).join(' | ') : '';
});
</script>

<template>
  <a-card v-if="loading" class="mb-6">
    <a-spin tip="加载中..." class="block py-8" />
  </a-card>
  <a-card v-else-if="notFound" class="mb-6">
    <a-empty description="受试者不存在，请检查受试者编号是否正确" />
  </a-card>
  <a-card v-else-if="subject" class="mb-6">
    <div class="flex items-center gap-4">
      <div class="flex-1">
        <h3 v-if="subjectName" class="text-lg font-semibold">
          {{ subjectName }}
        </h3>
        <p v-if="metadataText" class="text-gray-500">
          {{ metadataText }}
        </p>
      </div>
      <a-tag color="green">身份已核验</a-tag>
    </div>
  </a-card>
</template>
