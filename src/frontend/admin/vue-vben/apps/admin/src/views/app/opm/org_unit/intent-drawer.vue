<script setup lang="ts">
// 当前选中组织的申请抽屉，按原快照生成差异字段和一次性预览。
import type { Row } from '../../directory/model';
import type { IntentKind } from './intent';

import type { OrgTree } from '#/api/composables/enterprise-org';

import { computed, nextTick, ref } from 'vue';
import { useRouter } from 'vue-router';

import { useI18n } from '@vben/locales';

import { Button, Checkbox, Drawer, Input, Select } from 'ant-design-vue';

import { OsChange, OsFacts, OsNotice } from '#/components/os';

import DrawerDiscard from '../../directory/drawer-discard.vue';
import {
  closeCandidate,
  closeDecision,
  draftChanged,
  focusFirst,
  useDrawerKeys,
} from '../../directory/drawer-layer';
import { useWords } from '../../directory/words';
import { orgDeskRoute } from '../../workflow/entry';
import { blankIntent, destinationRows } from './intent';
import { intentChanges } from './intent-changes';
import { intentLabels } from './intent-labels';
import { useIntent } from './use-intent';

const props = defineProps<{
  all: Row[];
  kind: IntentKind;
  leaders: boolean;
  row: Row;
  tree: OrgTree;
}>();
const emit = defineEmits<{ close: []; saved: [] }>();
const { t } = useI18n({ messages: intentLabels, useScope: 'local' });
const w = useWords();
const {
  form,
  stage,
  busy,
  issue,
  decision,
  people,
  receipt,
  scope,
  evidence,
  checked,
  preview,
  confirm,
  edit,
} = useIntent(props, () => emit('saved'));
// 只有能打开这张单的人才给链接，没有去处时不带到别的待办。
const router = useRouter();
const origin = computed(() => {
  const caseId = receipt.value?.caseId;
  const name = caseId ? orgDeskRoute(router) : undefined;
  return name ? { name, query: { caseId } } : undefined;
});
const users = computed(() =>
  people.value.map((p) => ({
    value: p.id,
    label: [p.realname, p.username].filter(Boolean).join(' · '),
  })),
);
const destinations = computed(() =>
  destinationRows(props.all, props.row, props.kind).map((n) => ({
    value: n.id,
    label: n.history?.pathName,
  })),
);
const categories = computed(() =>
  ['DEPARTMENT', 'COMPANY', 'STORE', 'STALL', 'BRAND'].map((value) => ({
    value,
    label: t(value),
  })),
);
// 预览受阻时只展示本次获权的业务摘要和返回编辑入口。
const blocked = computed(() => decision.value?.route === 'BLOCKED');
const direct = computed(() => decision.value?.route === 'DIRECT');
const review = computed(() => decision.value?.review);
// 拟任负责人。这次没有涉及负责人就不列。
const leader = computed(() => {
  if (form.clear) return t('noOwner');
  return users.value.find((user) => user.value === form.leader)?.label;
});
const changes = computed(() =>
  intentChanges(
    {
      after: review.value?.after,
      kind: props.kind,
      leader: leader.value,
      row: props.row,
      target: destinations.value.find((n) => n.value === form.target)?.label,
    },
    { t, w },
  ),
);
// 哪天生效、牵连多少，数字由服务端核定，省略就是 0。
const effects = computed(() => [
  { key: 'date', label: t('date'), value: form.date },
  {
    key: 'children',
    label: t('children'),
    value: review.value?.descendants ?? 0,
  },
  { key: 'books', label: t('books'), value: review.value?.books ?? 0 },
  { key: 'reason', label: t('reason'), value: form.reason },
  ...(direct.value
    ? [
        {
          key: 'policy',
          label: t('policy'),
          value: decision.value?.policyVersion,
        },
      ]
    : []),
]);
// 停用和合并要先说清影响。
const stopping = computed(
  () => props.kind === 'MERGE' || props.kind === 'DISABLE',
);
// 主按钮写这一步要做什么，不统一写确定。
const confirmText = computed(() => {
  if (issue.value === 'unknown') return 'retry';
  if (direct.value) return 'save';
  if (stage.value === 'submit') return 'submit';
  return receipt.value ? 'check' : 'draft';
});
const initialForm = blankIntent(props.kind, props.row, props.tree);
const confirming = ref(false);
const candidateOpen = ref(false);
const leaderSelect = ref();
const intentBody = ref<HTMLElement>();
let priorFocus: HTMLElement | null = null;

// 关闭、取消与 Drawer 的 Esc 共用同一草稿保护，不改变 preview/apply 链。
function requestClose() {
  const action = closeDecision({
    busy: busy.value,
    candidate: candidateOpen.value,
    confirming: confirming.value,
    // 已办回执可直接退出。结果未知时须明确提示，保留原请求可供重试。
    dirty:
      issue.value === 'unknown' ||
      (props.kind === 'LEADER' &&
        !receipt.value &&
        draftChanged(initialForm, form)),
  });
  if (['blocked', 'candidate', 'continue'].includes(action)) return;
  if (action === 'confirm') {
    priorFocus = document.activeElement as HTMLElement | null;
    confirming.value = true;
    return;
  }
  emit('close');
}

// 继续只关闭确认层并恢复原焦点，放弃才通知父层卸载草稿。
function continueEdit() {
  confirming.value = false;
  void nextTick(() => priorFocus?.focus());
}
function discard() {
  confirming.value = false;
  emit('close');
}

// 负责人候选先收层并回焦；其余 Tab 不离开当前抽屉。
function candidateEscape(event: KeyboardEvent) {
  const control = leaderSelect.value?.$el?.querySelector('input');
  closeCandidate(
    event,
    candidateOpen.value,
    (value) => (candidateOpen.value = value),
    control,
  );
}
// Ant 的过渡期间容器可能仍隐藏，完成后只补尚未进入表单的首焦点。
function afterOpen(open: boolean) {
  if (!open || stage.value !== 'edit') return;
  const body = intentBody.value;
  if (!body || confirming.value || body.contains(document.activeElement))
    return;
  // 设置负责人先选人，其余从第一项填起。
  if (props.kind === 'LEADER') leaderSelect.value?.focus();
  else focusFirst(body);
}

// 活动层以真实容器为界，确认层有自己的按键处理。
useDrawerKeys(intentBody, confirming, requestClose);
</script>
<template>
  <Drawer
    :open="true"
    :title="t(kind)"
    width="min(480px, 100vw)"
    :mask-closable="false"
    :keyboard="false"
    :autofocus="false"
    :closable="!busy"
    @after-open-change="afterOpen"
    @close="requestClose"
  >
    <div
      ref="intentBody"
      @keydown.capture="candidateEscape"
      data-testid="org-intent"
      class="org-intent"
    >
      <div class="intent-now">
        <span>{{ t('before') }}</span>
        <strong>{{ row.history?.pathName }}</strong>
      </div>
      <OsNotice
        v-if="issue"
        :kind="issue === 'noScope' ? 'note' : 'warn'"
        role="alert"
      >
        {{ t(issue) }}
      </OsNotice>
      <template v-if="stage === 'edit'">
        <fieldset :disabled="busy">
          <!-- 停用和合并先说清影响，再填日期和事由。 -->
          <OsNotice v-if="stopping" data-testid="intent-stop" kind="warn">
            {{ w(`impact.stop.${kind}`) }} {{ t('stop') }}
          </OsNotice>
          <label v-if="kind === 'CREATE'" class="intent-field">
            <span>{{ t('category') }}</span>
            <Select
              v-model:value="form.category"
              :options="categories"
              :disabled="busy"
            />
          </label>
          <label
            v-if="kind === 'CREATE' || kind === 'RENAME'"
            class="intent-field"
          >
            <span>{{ t('name') }}</span>
            <Input
              v-model:value="form.name"
              data-testid="intent-name"
              :maxlength="100"
            />
          </label>
          <!-- 编码只在新增时填写，以后不能改。 -->
          <label v-if="kind === 'CREATE'" class="intent-field">
            <span>{{ t('code') }}</span>
            <Input
              v-model:value="form.code"
              data-testid="intent-code"
              :maxlength="64"
            />
          </label>
          <label
            v-if="kind === 'CREATE' && form.category === 'BRAND'"
            class="intent-field"
          >
            <span>{{ t('brand') }}</span>
            <Input v-model:value="form.brand" :maxlength="64" />
          </label>
          <template v-if="leaders && (kind === 'LEADER' || kind === 'CREATE')">
            <p v-if="kind === 'LEADER'">
              {{ t('previous') }} ·
              {{
                row.leaderName || (row.leaderId ? t('failed') : t('noOwner'))
              }}
            </p>
            <label class="intent-field">
              <span>{{ t('leader') }}</span>
              <Select
                ref="leaderSelect"
                v-model:value="form.leader"
                :open="candidateOpen"
                @dropdown-visible-change="candidateOpen = $event"
                data-testid="intent-leader"
                allow-clear
                show-search
                option-filter-prop="label"
                :options="users"
                :disabled="busy || form.clear"
              />
            </label>
            <Checkbox
              v-if="kind === 'LEADER' && row.leaderId"
              v-model:checked="form.clear"
              :disabled="busy"
              @change="form.leader = undefined"
            >
              {{ t('clear') }}
            </Checkbox>
            <p class="intent-note">{{ t('note') }}</p>
          </template>
          <label
            v-if="kind === 'MOVE' || kind === 'MERGE'"
            class="intent-field"
          >
            <span>{{ t(kind === 'MOVE' ? 'parent' : 'target') }}</span>
            <Select
              v-model:value="form.target"
              data-testid="intent-target"
              show-search
              option-filter-prop="label"
              :disabled="busy"
              :options="destinations"
            />
          </label>
          <label class="intent-field">
            <span>{{ t('date') }}</span>
            <Input
              v-model:value="form.date"
              type="date"
              :min="tree.today"
              data-testid="intent-date"
            />
            <small class="intent-note">{{ t('today') }}</small>
          </label>
          <label class="intent-field">
            <span>{{ t('reason') }}</span>
            <Input.TextArea
              v-model:value="form.reason"
              data-testid="intent-reason"
              :maxlength="500"
              :rows="3"
            />
          </label>
        </fieldset>
      </template>
      <section v-else-if="blocked" data-testid="intent-blocked">
        <OsNotice kind="warn">{{ decision?.issue || t('blocked') }}</OsNotice>
        <ul v-if="review?.warnings?.length" class="intent-blockers">
          <li v-for="(notice, i) in review.warnings" :key="i">{{ notice }}</li>
        </ul>
      </section>
      <template v-else-if="review">
        <OsNotice>{{ t(direct ? 'direct' : 'approval') }}</OsNotice>
        <OsNotice v-if="stopping" kind="warn">
          {{ w(`impact.stop.${kind}`) }}
        </OsNotice>
        <OsChange :keep="w('impact.keep')" :rows="changes" />
        <OsFacts :rows="effects" />
        <label
          v-if="!direct && scope && !receipt && evidence.length > 0"
          class="intent-field"
        >
          <span>{{ t('file') }}</span>
          <Select
            v-model:value="form.file"
            :disabled="busy || issue === 'unknown'"
            :options="evidence.map((x) => ({ value: x.id, label: x.name }))"
          />
        </label>
        <template v-if="receipt">
          <OsNotice kind="good">
            {{ t(stage === 'sent' ? 'sent' : 'drafted') }}
          </OsNotice>
          <p v-if="stage === 'submit'">
            {{ t('reviewers') }} · {{ checked?.reviewers?.join(' → ') }}
          </p>
          <p v-else-if="stage === 'drafted'">
            {{ checked?.missing?.join('、') || checked?.issue }} {{ t('info') }}
          </p>
          <RouterLink
            v-if="origin"
            class="os-link"
            data-testid="intent-origin"
            :to="origin"
          >
            {{ t('go') }}
          </RouterLink>
        </template>
      </template>
      <footer>
        <Button
          data-testid="intent-cancel"
          :disabled="busy"
          @click="requestClose"
        >
          {{ t(receipt ? 'close' : 'cancel') }}
        </Button>
        <Button
          v-if="stage === 'edit'"
          data-testid="intent-preview"
          type="primary"
          :loading="busy"
          @click="preview"
        >
          {{ t('preview') }}
        </Button>
        <template v-else>
          <Button
            v-if="!receipt && issue !== 'unknown'"
            :disabled="busy"
            @click="edit"
          >
            {{ t('edit') }}
          </Button>
          <Button
            v-if="
              !blocked &&
              (direct || scope) &&
              stage !== 'sent' &&
              (stage !== 'drafted' || !!issue)
            "
            data-testid="intent-confirm"
            type="primary"
            :loading="busy"
            @click="confirm"
          >
            {{ t(confirmText) }}
          </Button>
        </template>
      </footer>
      <DrawerDiscard
        :open="confirming"
        :unknown="issue === 'unknown'"
        @continue="continueEdit"
        @discard="discard"
      />
    </div>
  </Drawer>
</template>
<style scoped>
.org-intent {
  position: relative;
  display: grid;
  gap: var(--os-s4);
  align-content: start;
  min-height: 100%;
}

.org-intent fieldset {
  display: grid;
  gap: var(--os-s4);
  min-width: 0;
  padding: 0;
  margin: 0;
  border: 0;
}

/* 先写清现在办的是哪个组织。 */
.intent-now {
  display: grid;
  gap: 2px;
  padding: var(--os-s3);
  overflow-wrap: anywhere;
  background: var(--os-sunken);
  border-radius: var(--os-r-md);

  & > span {
    font-size: var(--os-t-sm);
    color: var(--os-ink-2);
  }
}

.intent-field {
  display: grid;
  gap: var(--os-s1);

  & > span {
    font-weight: var(--os-w-medium);
  }
}

.intent-note {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.intent-blockers {
  padding-left: 20px;
  margin: var(--os-s3) 0 0;
  list-style: disc;
}

/* 按钮留在侧栏底部，内容再长也看得见。 */
.org-intent > footer {
  position: sticky;
  bottom: calc(var(--os-s5) * -1);
  z-index: 1;
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
  padding: var(--os-s3) 0;
  margin-bottom: calc(var(--os-s5) * -1);
  background: var(--os-surface);
  border-top: var(--os-bw) solid var(--os-line);
}
</style>
