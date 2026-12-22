<script setup lang="ts">
import type { Row } from '../../directory/model';

// 只从当前业务日的整树响应选取独立核准事项，原文预览后再确认。
import type {
  OrgApplication,
  OrgReview,
  OrgTree,
} from '#/api/composables/enterprise-org';

import { computed, onBeforeUnmount, ref, watch } from 'vue';

import { useI18n } from '@vben/locales';

import {
  Alert,
  Button,
  Descriptions,
  Drawer,
  Select,
  Tag,
} from 'ant-design-vue';

import { enterpriseOrg } from '#/api/composables/enterprise-org';

import { messages } from '../../directory/locales';
import { useReview } from '../../permission/role/review';
import { zoneLabel } from '../../presentation';
import { approvalsFor, matchesReview } from './approval';
import { visibleBrands } from './history';

const props = defineProps<{ row: Row; tree: OrgTree }>();
const emit = defineEmits<{ close: []; denied: []; saved: [] }>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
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
    :width="580"
    :title="t('orgReview')"
    :mask-closable="!busy"
    :closable="!busy"
    :keyboard="!busy"
    @close="emit('close')"
  >
    <div class="space-y-4" data-testid="org-approval-drawer">
      <p class="break-words font-medium">
        {{ row.history?.pathName || row.name }}
      </p>
      <Alert
        v-if="options.length === 0"
        type="info"
        show-icon
        :message="t('orgEmpty')"
      />
      <Select
        v-else-if="!impact"
        v-model:value="selected"
        class="w-full"
        :disabled="busy || issue === 'stale'"
        data-testid="org-approval"
        :options="options"
        :placeholder="t('orgSelect')"
      />
      <!-- 核准内容仅供核对，申请不接受人工重填。 -->
      <Descriptions v-if="choice" size="small" :column="1" bordered>
        <Descriptions.Item :label="t('orgApproval')">
          {{ choice.approvalId }}
        </Descriptions.Item>
        <Descriptions.Item :label="t('orgAction')">
          {{ t(`orgActions.${choice.action}`) }}
        </Descriptions.Item>
        <Descriptions.Item :label="t('orgStart')">
          {{ choice.effectiveOn }}
          {{
            zoneLabel(
              tree.timeZone ?? '',
              locale || 'zh-CN',
              choice.effectiveOn,
            )
          }}
        </Descriptions.Item>
        <Descriptions.Item v-if="choice.name" :label="t('name')">
          {{ choice.name }}
        </Descriptions.Item>
        <Descriptions.Item v-if="choice.code" :label="t('code')">
          {{ choice.code }}
        </Descriptions.Item>
        <Descriptions.Item v-if="choice.kind" :label="t('orgCategory')">
          {{ t(`orgKinds.${choice.kind}`) }}
        </Descriptions.Item>
        <Descriptions.Item v-if="choice.brand" :label="t('orgBrand')">
          {{ brands.get(choice.brand) || t('orgUnverified') }}
        </Descriptions.Item>
        <Descriptions.Item v-if="choice.leaderId" :label="t('orgOwner')">
          {{ names.get(choice.leaderId) || t('orgUnreadable') }}
        </Descriptions.Item>
        <Descriptions.Item v-if="choice.parentId" :label="t('orgParent')">
          {{ paths.get(choice.parentId) || t('orgUnreadable') }}
        </Descriptions.Item>
        <Descriptions.Item v-if="choice.mergeId" :label="t('orgMerge')">
          {{ paths.get(choice.mergeId) || t('orgUnreadable') }}
        </Descriptions.Item>
        <Descriptions.Item :label="t('orgReason')">
          {{ choice.reason || '—' }}
        </Descriptions.Item>
      </Descriptions>
      <!-- 预览反映生效时点，原路径和目标路径均由服务端核定。 -->
      <section
        v-if="impact && issue !== 'blocked'"
        data-testid="org-impact"
        class="space-y-3"
      >
        <Tag color="blue">
          {{ t(impact.scheduled ? 'orgScheduled' : 'orgImmediate') }}
        </Tag>
        <Descriptions :column="1" size="small">
          <Descriptions.Item :label="t('orgTime')">
            {{ impact.effectiveAt }}
          </Descriptions.Item>
          <Descriptions.Item :label="t('orgBefore')">
            {{ impact.before || '—' }}
          </Descriptions.Item>
          <Descriptions.Item :label="t('orgAfter')">
            {{ impact.after || '—' }}
          </Descriptions.Item>
          <Descriptions.Item :label="t('orgDescendants')">
            {{ impact.descendants ?? 0 }}
          </Descriptions.Item>
          <Descriptions.Item :label="t('orgBooks')">
            {{ impact.books ?? 0 }}
          </Descriptions.Item>
        </Descriptions>
        <Alert
          v-for="warning in impact.warnings"
          :key="warning"
          type="warning"
          show-icon
          :message="warning"
        />
      </section>
      <Alert
        v-if="issue"
        type="error"
        show-icon
        :message="t(issue === 'retry' ? 'orgRetry' : issue)"
      />
      <!-- 未预览不得递交，响应丢失后仅重试相同请求。 -->
      <div class="flex justify-end gap-2">
        <Button :disabled="busy" @click="emit('close')">
          {{ t('orgClose') }}
        </Button>
        <Button v-if="impact && !issue" :disabled="busy" @click="clear()">
          {{ t('orgBack') }}
        </Button>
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
      </div>
    </div>
  </Drawer>
</template>
