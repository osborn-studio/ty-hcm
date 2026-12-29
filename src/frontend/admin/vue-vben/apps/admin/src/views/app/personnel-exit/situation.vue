<script setup lang="ts">
// 图45、48原截止与在办修改分开显示，受阻单据只跳转工作台。
import type { Row } from './list';

import { computed } from 'vue';
import { useRouter } from 'vue-router';

import { personnelLabel } from '#/api';
import { PersonnelTag } from '#/views/app/personnel/shared';

import zh from '../../../locales/langs/zh-CN/personnelExit.json';
import { retention } from './detail';
import { t } from './presentation';

const props = defineProps<{ full?: boolean; row: Row }>(); // 详情展示历史
const router = useRouter();
const removal = computed(() => retention(props.row));
const links = computed(() =>
  props.row.history?.filter((x) => props.full || x.active),
);
const stuck = computed(
  () =>
    props.row.blockedReason ||
    [zh.blocked, zh.failed].includes(props.row.tab ?? '') ||
    props.row.actions?.some((x) =>
      ['CONTINUE', 'REASSIGN', 'TERMINATE', 'VERIFY_EXIT_REPLACEMENT'].includes(
        x,
      ),
    ),
);
const kinds: Record<string, string> = {
  RESCHEDULE_EXIT: 'EXIT_DATE',
  CANCEL_EXIT: 'EXIT_CANCEL',
  RESTORE_EXIT: 'EXIT_CORRECT',
};
</script>
<template>
  <div class="space-y-1 whitespace-normal break-words">
    <p>{{ row.situation }}</p>
    <p v-if="removal">{{ t(removal.key) }} {{ removal.value }}</p>
    <p v-if="row.blockedReason" class="text-destructive">
      {{ row.blockedReason }}
    </p>
    <!-- 在办修改和历史不覆盖当前有效的最后工作日。 -->
    <p v-for="(link, i) in links" :key="i" class="flex flex-wrap gap-1">
      <span v-if="link.kind">{{
        personnelLabel('matter', kinds[link.kind] ?? link.kind)
      }}</span>
      <span>{{ link.lastDay }}</span>
      <PersonnelTag :value="link.execution || link.state" />
    </p>
    <p v-if="full && row.changePending" class="text-orange-600">
      {{ t('waiting') }}
    </p>
    <a-button
      v-if="stuck && router.hasRoute('PersonnelPending')"
      type="link"
      size="small"
      @click="
        router.push({ name: 'PersonnelPending', query: { tab: 'blocked' } })
      "
    >
      {{ t('stuck') }}
    </a-button>
  </div>
</template>
