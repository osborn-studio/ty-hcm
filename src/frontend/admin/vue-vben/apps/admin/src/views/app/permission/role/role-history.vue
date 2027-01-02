<script setup lang="ts">
// 历史修订仅可回看，不能把曾经发布的版本当成审批模板。
import type { RoleTemplate } from '#/api/composables/enterprise-roles';

import { computed } from 'vue';

import { $t, useI18n } from '@vben/locales';

import dayjs from 'dayjs';

import { OsTimeline } from '#/components/os';

import { messages } from './definition-messages';
import RuleText from './rule-text.vue';

const props = defineProps<{ data: RoleTemplate }>();
const { t } = useI18n({ messages, useScope: 'local' });

// 模板更新有单独的叫法，其余动作沿用角色动作名。
function actionText(action?: string) {
  return action === 'EDIT' ? t('templateEdit') : t(action || 'heading');
}
const entries = computed(() => props.data.history ?? []);
const rows = computed(() =>
  entries.value.map((item, key) => ({
    key,
    note: item.reason || $t('os.none'),
    text: `${actionText(item.action)} · ${t('version', { n: item.version })}`,
    time: item.at ? dayjs(item.at).format('YYYY-MM-DD HH:mm') : $t('os.none'),
  })),
);
</script>
<template>
  <p v-if="rows.length === 0" class="access-hint">{{ t('noHistory') }}</p>
  <OsTimeline
    v-else
    data-testid="role-history"
    :label="t('history')"
    :rows="rows"
  >
    <template #default="{ row }">
      <div>{{ row.text }}</div>
      <p>{{ t('reason') }} · {{ row.note }}</p>
      <!-- 当时的权限先收起，条数写在外面。 -->
      <details
        v-if="entries[Number(row.key)]?.rules?.length"
        class="access-more"
      >
        <summary>
          {{
            $t('osAccess.role.historyRules', {
              count: entries[Number(row.key)]?.rules?.length,
            })
          }}
        </summary>
        <RuleText
          v-for="(rule, index) in entries[Number(row.key)]?.rules"
          :key="index"
          :rule="rule"
          :target="data"
        />
      </details>
      <p v-else>{{ t('emptyRules') }}</p>
    </template>
  </OsTimeline>
</template>
<style scoped src="../../access/access.css"></style>
