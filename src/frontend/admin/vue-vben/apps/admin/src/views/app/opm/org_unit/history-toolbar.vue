<script setup lang="ts">
// 组织管理原页共用一份生效树、责任及候选差异。业务日期无需时间戳转换。
import type { OrgTree } from '#/api/composables/enterprise-org';

import { computed, onDeactivated, ref, watch } from 'vue';

import { useI18n } from '@vben/locales';

import { Button, Drawer, Input } from 'ant-design-vue';

import { OsFacts, OsNotice, OsStatus } from '#/components/os';

import { useWords } from '../../directory/words';
import { zoneLabel } from '../../presentation';
import { effectivePeriod } from './history';
import { historyLabels } from './history-labels';

const props = defineProps<{ loading?: boolean; tree: OrgTree }>();
const emit = defineEmits<{ observe: [day: string] }>();
const { t, locale } = useI18n({ messages: historyLabels, useScope: 'local' });
const w = useWords();
const opened = ref(false);
let requestedDay = props.tree.day;
const facts = computed(() => props.tree.facts);
// 有完整资料时才显示人数，这时省略的数字就是 0。
const counts = computed(() => {
  const made = facts.value;
  return [
    { key: 'people', label: t('orgPeople'), value: made?.people ?? 0 },
    {
      key: 'employments',
      label: t('orgEmployments'),
      value: made?.employments ?? 0,
    },
    { key: 'segments', label: t('orgSegments'), value: made?.segments ?? 0 },
    { key: 'costs', label: t('orgCosts'), value: made?.costs ?? 0 },
    { key: 'postings', label: t('orgPostings'), value: made?.postings ?? 0 },
  ];
});
// 责任关系按稳定编号关联同日路径，缺少可见组织时不推断名称。
const paths = computed(
  () =>
    new Map(
      (props.tree.items ?? []).map((item) => [item.node?.id, item.pathName]),
    ),
);
const issue = computed(() => {
  if (facts.value?.issue)
    return facts.value.issue === 'CONFLICT' ? 'orgConflict' : 'orgMissing';
  if (!facts.value || facts.value.pending) return 'orgPending';
  return '';
});
// 观察日变更和离开页面后释放旧明细。
function close() {
  opened.value = false;
  requestedDay = props.tree.day;
}
watch(() => props.tree, close);
onDeactivated(close);

// 原生日期输入以完整日历日期提交，清空时返回企业当天。
function change(event: Event) {
  const control = event.target as HTMLInputElement;
  // 输入和失焦可能连续触发同一日，整棵树只请求一次。
  if (
    props.loading ||
    !control.validity.valid ||
    requestedDay === control.value
  )
    return;
  requestedDay = control.value;
  emit('observe', requestedDay);
}
</script>

<template>
  <!-- 看哪一天的组织。时区写在旁边，不让人猜。 -->
  <label class="toolbar-day">
    <span>{{ t('orgDay') }}</span>
    <Input
      data-testid="org-day"
      type="date"
      :value="tree.day"
      :disabled="loading"
      @change="change"
    />
    <span class="toolbar-zone">{{
      zoneLabel(tree.timeZone ?? '', locale || 'zh-CN', tree.day)
    }}</span>
  </label>
  <!-- 看的不是今天时只能看，给一个回到今天的按钮。 -->
  <template v-if="tree.day !== tree.today">
    <OsStatus kind="note">{{ t('orgReadonly') }}</OsStatus>
    <Button
      data-testid="org-today"
      :disabled="loading"
      @click="emit('observe', '')"
    >
      {{ t('orgToday') }}
    </Button>
  </template>
  <Button data-testid="org-summary" :disabled="loading" @click="opened = true">
    {{ t('orgSummary') }}
  </Button>
  <!-- 明细始终依据已获权的整棵树，名称搜索不改变统计口径。 -->
  <Drawer
    v-if="opened"
    :open="true"
    width="min(480px, 100vw)"
    :title="t('orgSummary')"
    @close="close"
  >
    <div class="toolbar-summary">
      <p>
        {{ t('orgDay') }} {{ tree.day }} ·
        {{ zoneLabel(tree.timeZone ?? '', locale || 'zh-CN', tree.day) }}
      </p>
      <OsNotice v-if="issue" data-testid="org-issue" kind="warn">
        {{ t(issue) }}
      </OsNotice>
      <OsFacts v-else-if="facts" data-testid="org-counts" :rows="counts" />
      <!-- 责任主体仅按当前返回的有效期间展示。 -->
      <section data-testid="org-parties">
        <h3>{{ t('orgParties') }}</h3>
        <p v-if="!facts?.parties?.length">{{ t('orgNone') }}</p>
        <ul v-else>
          <li v-for="(party, index) in facts?.parties" :key="index">
            <strong>
              {{ t(`orgDuties.${party.duty}`) }} · {{ party.party }}
            </strong>
            <p>{{ paths.get(party.orgId) || t('orgUnreadable') }}</p>
            <p>{{ effectivePeriod(party.from, party.until, locale) }}</p>
          </li>
        </ul>
      </section>
      <!-- 新旧候选差异不能被解释为自动新增授权。 -->
      <section data-testid="org-differences">
        <h3>{{ t('orgDifferences') }}</h3>
        <p v-if="!tree.differences?.length">{{ t('orgNone') }}</p>
        <ul v-else>
          <li v-for="(changeRow, index) in tree.differences" :key="index">
            <OsStatus kind="note">
              {{ t(`orgChanges.${changeRow.kind}`) }}
            </OsStatus>
            <p>{{ paths.get(changeRow.orgId) || t('orgUnreadable') }}</p>
            <p>
              {{ changeRow.before || w('none') }} →
              {{ changeRow.after || w('none') }}
            </p>
          </li>
        </ul>
      </section>
    </div>
  </Drawer>
</template>
<style scoped>
.toolbar-day {
  display: flex;
  gap: var(--os-s2);
  align-items: center;

  @media (width <= 760px) {
    width: 100%;
  }

  & > span {
    flex: none;
  }

  & > :deep(.ant-input) {
    width: 160px;

    @media (width <= 760px) {
      flex: 1;
      width: auto;
    }
  }
}

.toolbar-zone {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

/* 人数、责任主体和差异从上往下排。 */
.toolbar-summary {
  display: grid;
  gap: var(--os-s5);

  p {
    margin: 0;
    color: var(--os-ink-2);
  }

  h3 {
    margin: 0 0 var(--os-s1);
    font-weight: var(--os-w-bold);
  }

  ul {
    padding: 0;
    margin: 0;
    list-style: none;
  }

  li {
    padding: var(--os-s2) 0;
    overflow-wrap: anywhere;
    border-bottom: var(--os-bw) solid var(--os-line);
  }
}
</style>
