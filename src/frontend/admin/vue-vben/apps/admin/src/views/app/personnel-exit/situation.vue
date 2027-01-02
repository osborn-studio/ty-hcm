<script setup lang="ts">
// 图45、48原截止与在办修改分开显示，受阻单据只跳转工作台。
import type { Row } from './list';

import { computed } from 'vue';
import { useRouter } from 'vue-router';

import { personnelLabel } from '#/api';
import { OsNotice, OsStatus } from '#/components/os';
import { PersonnelTag } from '#/views/app/personnel/shared';

import zh from '../../../locales/langs/zh-CN/personnelExit.json';
import { linkProgress, requiresRecheck, retention } from './detail';
import { hasBlock } from './list';
import { t } from './presentation';

const props = defineProps<{ full?: boolean; row: Row }>(); // 详情展示历史
const router = useRouter();
const removal = computed(() => retention(props.row));
const links = computed(() =>
  props.row.history?.filter((x) => props.full || x.active),
);
const stuck = computed(() => hasBlock(props.row));
const kinds: Record<string, string> = {
  RESCHEDULE_EXIT: 'EXIT_DATE',
  CANCEL_EXIT: 'EXIT_CANCEL',
  RESTORE_EXIT: 'EXIT_CORRECT',
};
</script>
<template>
  <div class="space-y-1 whitespace-normal break-words">
    <p v-if="row.situation">
      <!-- 过了最后工作日还没确认的用红色提醒。 -->
      <OsStatus v-if="row.situation === zh.overdue" kind="bad">
        {{ row.situation }}
      </OsStatus>
      <template v-else>{{ row.situation }}</template>
    </p>
    <p v-if="removal">{{ t(removal.key) }} {{ removal.value }}</p>
    <p v-if="row.blockedReason">
      <OsStatus kind="bad">{{ row.blockedReason }}</OsStatus>
    </p>
    <!-- 在办修改和历史不覆盖当前有效的最后工作日。 -->
    <p v-for="(link, i) in links" :key="i" class="flex flex-wrap gap-1">
      <span v-if="link.kind">{{
        personnelLabel('matter', kinds[link.kind] ?? link.kind)
      }}</span>
      <span>{{ link.lastDay }}</span>
      <OsStatus v-if="requiresRecheck(link)" kind="note">
        {{ t('requiresRecheck') }}
      </OsStatus>
      <PersonnelTag
        v-for="state in linkProgress(link)"
        :key="state"
        :value="state"
      />
    </p>
    <OsNotice v-if="full && row.changePending">{{ t('waiting') }}</OsNotice>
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
