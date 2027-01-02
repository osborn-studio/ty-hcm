<script setup lang="ts">
import type { Row } from '../../directory/model';

// 只从当前业务日的整树响应选取独立核准事项，原文预览后再确认。
import type {
  OrgApplication,
  OrgApproval,
  OrgReview,
  OrgTree,
} from '#/api/composables/enterprise-org';

import { computed, onBeforeUnmount, ref, watch } from 'vue';

import { useI18n } from '@vben/locales';

import { Button, Drawer, Select } from 'ant-design-vue';

import { enterpriseOrg } from '#/api/composables/enterprise-org';
import { OsChange, OsFacts, OsNotice, OsStatus } from '#/components/os';

import { messages } from '../../directory/locales';
import { useWords } from '../../directory/words';
import { useReview } from '../../permission/role/review';
import { zoneLabel } from '../../presentation';
import { approvalsFor, matchesReview } from './approval';
import { visibleBrands } from './history';

const props = defineProps<{ row: Row; tree: OrgTree }>();
const emit = defineEmits<{ close: []; denied: []; saved: [] }>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
const w = useWords();
const selected = ref<string>();
const approvals = computed(() => approvalsFor(props.tree, props.row.id));
const choice = computed(() =>
  approvals.value.find((item) => item.approvalId === selected.value),
);
// 所有展示关联都来自同一份授权快照，缺资料时不展示编号。
const paths = computed(
  () =>
    new Map(
      (props.tree.items ?? []).map((item) => [item.node?.id, item.pathName]),
    ),
);
const names = computed(
  () =>
    new Map(
      (props.tree.items ?? []).map((item) => [
        item.node?.leaderId,
        item.node?.leaderName,
      ]),
    ),
);
const brands = computed(() => visibleBrands(props.tree));
// 同名组织和同日多件必须同时显示动作、目标和核准编号。
const options = computed(() =>
  approvals.value.map((item) => ({
    value: item.approvalId,
    label: [
      item.effectiveOn,
      t(`orgActions.${item.action}`),
      item.name,
      item.approvalId,
    ]
      .filter(Boolean)
      .join(' · '),
  })),
);
type Receipt = Awaited<ReturnType<typeof enterpriseOrg.ApplyOrg>>;
const { impact, busy, issue, clear, preview, confirm } = useReview<
  OrgApplication,
  OrgReview,
  Receipt
>({
  preview: enterpriseOrg.PreviewOrg,
  apply: enterpriseOrg.ApplyOrg,
  valid: (result) => matchesReview(props.tree, choice.value, result),
  denied: () => emit('denied'),
  saved: () => emit('saved'),
});
// 核准件上写了什么就列什么，没有写的不占一行。编号读不到名称时说明没读到。
const details = computed(() => {
  const made = choice.value;
  if (!made) return [];
  const day = made.effectiveOn;
  const zone = zoneLabel(
    props.tree.timeZone ?? '',
    locale?.value || 'zh-CN',
    day,
  );
  const rows = [
    { key: 'orgApproval', value: made.approvalId },
    { key: 'orgAction', value: t(`orgActions.${made.action}`) },
    { key: 'orgStart', value: `${day} ${zone}` },
    { key: 'name', value: made.name },
    { key: 'code', value: made.code },
    { key: 'orgCategory', value: made.kind && t(`orgKinds.${made.kind}`) },
  ].filter((row) => row.value);
  return [...rows, ...relations(made)].map((row) => ({
    ...row,
    label: t(row.key),
  }));
});
// 品牌、负责人、上级和并入组织都要换成名称，事由没有写也要说明。
function relations(made: OrgApproval) {
  const unread = t('orgUnreadable');
  const rows = [
    [
      made.brand,
      'orgBrand',
      brands.value.get(made.brand ?? ''),
      'orgUnverified',
    ],
    [made.leaderId, 'orgOwner', names.value.get(made.leaderId)],
    [made.parentId, 'orgParent', paths.value.get(made.parentId)],
    [made.mergeId, 'orgMerge', paths.value.get(made.mergeId)],
  ] as const;
  return [
    ...rows.flatMap(([id, key, text, missing]) =>
      id ? [{ key, value: text || (missing ? t(missing) : unread) }] : [],
    ),
    { key: 'orgReason', value: made.reason },
  ];
}
// 停用和合并先说清影响，路径前后由服务端核定。
const stopping = computed(() =>
  ['DISABLE', 'MERGE'].includes(choice.value?.action ?? ''),
);
const changes = computed(() => [
  {
    label: w('impact.path'),
    before: impact.value?.before,
    after: impact.value?.after,
  },
]);
const effects = computed(() => [
  { key: 'time', label: t('orgTime'), value: impact.value?.effectiveAt },
  {
    key: 'descendants',
    label: t('orgDescendants'),
    value: impact.value?.descendants ?? 0,
  },
  { key: 'books', label: t('orgBooks'), value: impact.value?.books ?? 0 },
]);
// 只允许本节点真实存在的核准事项；不得附带前端填写的字段。
function prepare() {
  const approvalId = choice.value?.approvalId;
  if (!approvalId || busy.value || impact.value) return;
  void preview({
    approvalId,
    guardVersion: props.tree.guardVersion,
    requestKey: crypto.randomUUID(),
  });
}
// 来源或目标变化后旧请求失效。
watch([() => props.tree, () => props.row], () => {
  clear();
  selected.value = undefined;
});
onBeforeUnmount(() => clear());
</script>
<template>
  <Drawer
    :open="true"
    width="min(480px, 100vw)"
    :title="t('orgReview')"
    :mask-closable="!busy"
    :closable="!busy"
    :keyboard="!busy"
    @close="emit('close')"
  >
    <div class="org-approval" data-testid="org-approval-drawer">
      <strong>{{ row.history?.pathName || row.name }}</strong>
      <OsNotice v-if="options.length === 0">{{ t('orgEmpty') }}</OsNotice>
      <Select
        v-else-if="!impact"
        v-model:value="selected"
        :aria-label="t('orgSelect')"
        :disabled="busy || issue === 'stale'"
        data-testid="org-approval"
        :options="options"
        :placeholder="t('orgSelect')"
      />
      <!-- 核准内容仅供核对，申请不接受人工重填。 -->
      <OsFacts v-if="choice" :rows="details" />
      <OsNotice v-if="stopping" kind="warn">
        {{ w(`impact.stop.${choice?.action}`) }}
      </OsNotice>
      <!-- 预览反映生效时点，原路径和目标路径均由服务端核定。 -->
      <section v-if="impact && issue !== 'blocked'" data-testid="org-impact">
        <OsStatus kind="note">
          {{ t(impact.scheduled ? 'orgScheduled' : 'orgImmediate') }}
        </OsStatus>
        <OsChange :keep="w('impact.keep')" :rows="changes" />
        <OsFacts :rows="effects" />
        <OsNotice v-for="warning in impact.warnings" :key="warning" kind="warn">
          {{ warning }}
        </OsNotice>
      </section>
      <!-- 出错的说法随错误种类走，结果不明时只能原样重试。 -->
      <OsNotice v-if="issue" kind="bad">
        {{ t(issue === 'retry' ? 'orgRetry' : issue) }}
      </OsNotice>
      <!-- 未预览不得递交，响应丢失后仅重试相同请求。 -->
      <footer>
        <Button :disabled="busy" @click="emit('close')">
          {{ t('orgClose') }}
        </Button>
        <Button v-if="impact && !issue" :disabled="busy" @click="clear()">
          {{ t('orgBack') }}
        </Button>
        <!-- 没有预览时主按钮是预览，预览以后换成确认。 -->
        <Button
          v-if="!impact && options.length > 0"
          data-testid="org-preview"
          type="primary"
          :loading="busy"
          :disabled="!choice || issue === 'stale'"
          @click="prepare"
        >
          {{ t('orgPreview') }}
        </Button>
        <Button
          v-if="impact && issue !== 'blocked'"
          data-testid="org-confirm"
          type="primary"
          :loading="busy"
          @click="confirm()"
        >
          {{ t(issue === 'retry' ? 'retrySave' : 'orgConfirm') }}
        </Button>
      </footer>
    </div>
  </Drawer>
</template>
<style scoped>
.org-approval,
.org-approval > section {
  display: grid;
  gap: var(--os-s4);
}

.org-approval > strong {
  overflow-wrap: anywhere;
}

.org-approval > footer {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
  padding-top: var(--os-s3);
  border-top: var(--os-bw) solid var(--os-line);
}
</style>
