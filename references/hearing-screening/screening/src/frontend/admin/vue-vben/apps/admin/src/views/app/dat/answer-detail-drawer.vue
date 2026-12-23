<script lang="ts" setup>
import type { screeningservicev1_AnswerCell as AnswerCell } from '#/api';

import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

// 答卷详情抽屉（DAT-05）：呈现答卷单元格三元组全量——含非当前问卷答卷
// （列不混排但此处可见，PRD §5.5 规则 2 边界）；答卷组只读，无任何编辑入口（AC-07）。
const answers = ref<AnswerCell[]>([]);
const subjectNo = ref('');

const [Drawer, drawerApi] = useVbenDrawer({
  onOpenChange(isOpen: boolean) {
    if (isOpen) {
      const data = drawerApi.getData<{
        answers: AnswerCell[];
        subjectNo?: string;
      }>();
      answers.value = data?.answers ?? [];
      subjectNo.value = data?.subjectNo ?? '';
    }
  },
});
</script>

<template>
  <Drawer :footer="false" :title="$t('page.dat.answerDrawer.title')">
    <!-- 无答卷空态 -->
    <a-empty
      v-if="answers.length === 0"
      :description="$t('page.dat.answerDrawer.empty')"
      class="mt-8"
    />
    <a-descriptions v-else :column="1" bordered size="small">
      <a-descriptions-item
        v-for="cell in answers"
        :key="cell.itemId"
        :label="cell.title"
      >
        {{ cell.label || cell.value || '—' }}
      </a-descriptions-item>
    </a-descriptions>
  </Drawer>
</template>
