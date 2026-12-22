<script setup lang="ts">
// 组织管理原页共用一份生效树、责任及候选差异。业务日期无需时间戳转换。
import type { OrgTree } from '#/api/composables/enterprise-org';

import { computed, onDeactivated, ref, watch } from 'vue';

import { useI18n } from '@vben/locales';

import {
  Alert,
  Button,
  Descriptions,
  Drawer,
  Input,
  Tag,
} from 'ant-design-vue';

import { zoneLabel } from '../../presentation';
import { effectivePeriod } from './history';
import { historyLabels } from './history-labels';

const props = defineProps<{ loading?: boolean; tree: OrgTree }>();
const emit = defineEmits<{ observe: [day: string] }>();
const { t, locale } = useI18n({ messages: historyLabels, useScope: 'local' });
const opened = ref(false);
let requestedDay = props.tree.day;
const facts = computed(() => props.tree.facts);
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
  <label class="flex items-center gap-2">
    {{ t('orgDay') }}
    <Input
      data-testid="org-day"
      class="w-40"
      type="date"
      :value="tree.day"
      :disabled="loading"
      @change="change"
    />
    <span class="text-muted-foreground text-sm">{{
      zoneLabel(tree.timeZone ?? '', locale || 'zh-CN', tree.day)
    }}</span>
  </label>
  <template v-if="tree.day !== tree.today">
    <Tag class="self-center">{{ t('orgReadonly') }}</Tag>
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
    :width="650"
    :title="t('orgSummary')"
    @close="close"
  >
    <div class="space-y-4">
      <p>
        {{ t('orgDay') }} {{ tree.day }} ·
        {{ zoneLabel(tree.timeZone ?? '', locale || 'zh-CN', tree.day) }}
      </p>
      <Alert
        v-if="issue"
        data-testid="org-issue"
        type="warning"
        show-icon
        :message="t(issue)"
      />
      <Descriptions
        v-else-if="facts"
        data-testid="org-counts"
        :column="2"
        size="small"
        bordered
      >
        <Descriptions.Item :label="t('orgPeople')">
          {{ facts.people ?? 0 }}
        </Descriptions.Item>
        <Descriptions.Item :label="t('orgEmployments')">
          {{ facts.employments ?? 0 }}
        </Descriptions.Item>
        <Descriptions.Item :label="t('orgSegments')">
          {{ facts.segments ?? 0 }}
        </Descriptions.Item>
        <Descriptions.Item :label="t('orgCosts')">
          {{ facts.costs ?? 0 }}
        </Descriptions.Item>
        <Descriptions.Item :label="t('orgPostings')">
          {{ facts.postings ?? 0 }}
        </Descriptions.Item>
      </Descriptions>
      <!-- 责任主体仅按当前返回的有效期间展示。 -->
      <section data-testid="org-parties">
        <h3 class="mb-2 font-semibold">{{ t('orgParties') }}</h3>
        <p v-if="!facts?.parties?.length">{{ t('orgNone') }}</p>
        <div
          v-for="(party, index) in facts?.parties"
          :key="index"
          class="border-b py-2"
        >
          <p>{{ paths.get(party.orgId) || t('orgUnreadable') }}</p>
          <p class="font-semibold">
            {{ t(`orgDuties.${party.duty}`) }} · {{ party.party }}
          </p>
          <p class="text-muted-foreground text-sm">
            {{ effectivePeriod(party.from, party.until, locale) }}
          </p>
        </div>
      </section>
      <!-- 新旧候选差异不能被解释为自动新增授权。 -->
      <section data-testid="org-differences">
        <h3 class="mb-2 font-semibold">{{ t('orgDifferences') }}</h3>
        <p v-if="!tree.differences?.length">{{ t('orgNone') }}</p>
        <p
          v-for="(changeRow, index) in tree.differences"
          :key="index"
          class="break-words border-b py-2"
        >
          <Tag>{{ t(`orgChanges.${changeRow.kind}`) }}</Tag>
          {{ paths.get(changeRow.orgId) || t('orgUnreadable') }} ·
          {{ changeRow.before || '—' }} →
          {{ changeRow.after || '—' }}
        </p>
      </section>
    </div>
  </Drawer>
</template>
