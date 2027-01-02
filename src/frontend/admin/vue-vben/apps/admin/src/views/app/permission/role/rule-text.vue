<script setup lang="ts">
// 回看历史时旧目录可能已经下线。缺少可见名称时原始依据仅留在高级信息。
import type {
  RoleTemplate,
  TemplateRule,
} from '#/api/composables/enterprise-roles';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import Dimensions from '../../access/dimensions.vue';
import { timeText } from '../../access/display';
import GrantFacts from '../../access/grant-facts.vue';
import { messages } from './definition-messages';
import { ruleName, ruleObjects } from './rule-display';
import { findItem } from './template';

const props = defineProps<{ rule: TemplateRule; target: RoleTemplate }>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
const item = computed(() => findItem(props.target, props.rule));
// 名称读不到时说明原因，不拿内部编号顶替。
const names = computed(() =>
  ruleObjects(props.target, props.rule, t('baseUnresolved')).join('、'),
);
</script>
<template>
  <div class="rule-text">
    <GrantFacts
      :can="ruleName(target, rule, t('baseUnresolved'))"
      :until="timeText(rule.until, locale)"
      :who="names"
    />
    <details class="access-more">
      <summary>{{ t('advanced') }}</summary>
      <p class="access-hint">
        {{ t('book', { id: rule.bookId }) }} ·
        {{ t('version', { n: rule.sourceVersion }) }} · {{ rule.itemId }}
      </p>
    </details>
    <!-- 角色模板回显保留五维原值，供管理核对。 -->
    <Dimensions advanced :item="item" :ids="rule.objectIds" />
  </div>
</template>
<style scoped src="../../access/access.css"></style>
<style scoped>
/* 几条规则挨着时用一条线隔开。 */
.rule-text {
  padding: var(--os-s2) 0;
  overflow-wrap: anywhere;
}

.rule-text + .rule-text {
  border-top: var(--os-bw) solid var(--os-line);
}
</style>
