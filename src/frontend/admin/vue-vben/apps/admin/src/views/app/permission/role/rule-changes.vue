<script setup lang="ts">
// 保存前的逐项对照：先写会收回什么和后果，再列每一项改前改后。
import type { RuleChange } from './rule-display';

import type {
  RoleTemplate,
  TemplateRule,
} from '#/api/composables/enterprise-roles';

import { computed } from 'vue';

import { $t, useI18n } from '@vben/locales';

import { OsChange, OsNotice, OsStatus } from '#/components/os';

import { timeText } from '../../access/display';
import { messages } from './definition-messages';
import MorePanel from './more-panel.vue';
import { ruleName, ruleObjects, takenBack } from './rule-display';
import RuleText from './rule-text.vue';

const props = defineProps<{
  /** 服务端算出的差异。 */
  changes: readonly RuleChange[];
  /** 名称取自这份已授权的目录。 */
  target: RoleTemplate;
}>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
const taken = computed(() =>
  takenBack(props.target, props.changes, t('baseUnresolved')),
);

// 整条规则不存在写「没有」，规则在而内容缺失时由对照表写「没有记录」。
function cell(
  rule: TemplateRule | undefined,
  text: (rule: TemplateRule) => string,
) {
  return rule ? text(rule) : $t('osAccess.role.nothing');
}

/** 范围和期限的改前改后，没变的不列。 */
function rows({ after, before }: RuleChange) {
  // 范围按名称写，期限按本地时间写。
  const who = (rule: TemplateRule) =>
    ruleObjects(props.target, rule, t('baseUnresolved')).join('、');
  const until = (rule: TemplateRule) => timeText(rule.until, locale?.value);
  return [
    {
      after: cell(after, who),
      before: cell(before, who),
      label: $t('osAccess.grant.who'),
    },
    {
      after: cell(after, until),
      before: cell(before, until),
      label: $t('osAccess.grant.until'),
    },
  ].filter((row) => row.after !== row.before);
}

// 每一项带上标题和对照行，模板里不重复计算。
const items = computed(() =>
  props.changes.map((change) => ({
    change,
    name: ruleName(
      props.target,
      change.before ?? change.after,
      t('baseUnresolved'),
    ),
    rows: rows(change),
  })),
);
</script>
<template>
  <div class="space-y-4">
    <OsNotice v-if="taken.length > 0" data-testid="rule-revoked" kind="warn">
      <strong>{{ $t('osAccess.role.taken', { count: taken.length }) }}</strong>
      <ul class="rule-taken">
        <li v-for="(item, index) in taken" :key="index">
          {{ [item.name, item.objects.join('、')].filter(Boolean).join(' · ') }}
        </li>
      </ul>
      {{ $t('osAccess.role.takenEffect') }}
    </OsNotice>
    <!-- 每一项单独成块，标题写事项，旁边写是新增、调整还是撤销。 -->
    <section
      v-for="(item, index) in items"
      :key="index"
      class="access-block space-y-2"
    >
      <h3>
        {{ item.name }}
        <OsStatus :kind="item.change.action === 'removed' ? 'warn' : 'note'">
          {{ t(item.change.action) }}
        </OsStatus>
      </h3>
      <OsChange v-if="item.rows.length > 0" :rows="item.rows" />
      <p v-else class="access-hint">{{ $t('osAccess.role.versionOnly') }}</p>
      <MorePanel :title="$t('osAccess.role.compare')">
        <template v-if="item.change.before">
          <p class="access-hint">{{ t('before') }}</p>
          <RuleText :rule="item.change.before" :target="target" />
        </template>
        <template v-if="item.change.after">
          <p class="access-hint">{{ t('after') }}</p>
          <RuleText :rule="item.change.after" :target="target" />
        </template>
      </MorePanel>
    </section>
    <p v-if="changes.length === 0">{{ t('unchanged') }}</p>
  </div>
</template>
<style scoped src="../../access/access.css"></style>
<style scoped>
/* 收回清单逐条列，名称长时折行。 */
.rule-taken {
  padding-left: var(--os-s4);
  margin: var(--os-s1) 0;
  list-style: disc;
}
</style>
