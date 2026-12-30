<script setup lang="ts">
// 当前选中组织的申请抽屉，按原快照生成差异字段和一次性预览。
import type { Row } from '../../directory/model';
import type { IntentKind } from './intent';

import type { OrgTree } from '#/api/composables/enterprise-org';

import { computed, nextTick, ref } from 'vue';

import { useI18n } from '@vben/locales';

import { Alert, Button, Checkbox, Drawer, Input, Select } from 'ant-design-vue';

import DrawerDiscard from '../../directory/drawer-discard.vue';
import {
  closeCandidate,
  closeDecision,
  draftChanged,
  useDrawerKeys,
} from '../../directory/drawer-layer';
import { blankIntent, destinationRows } from './intent';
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
  if (!open || props.kind !== 'LEADER' || stage.value !== 'edit') return;
  const body = intentBody.value;
  if (!body || confirming.value || body.contains(document.activeElement))
    return;
  leaderSelect.value?.focus();
}

// 活动层以真实容器为界，确认层有自己的按键处理。
useDrawerKeys(intentBody, confirming, requestClose);
</script>
<template>
  <Drawer
    :open="true"
    :title="t(kind)"
    width="min(500px, 100vw)"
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
      class="relative flex flex-col gap-4"
    >
      <div class="bg-accent rounded-lg px-4 py-3">
        <div class="text-muted-foreground text-xs">{{ t('before') }}</div>
        <strong>{{ row.history?.pathName }}</strong>
      </div>
      <Alert
        v-if="issue"
        :type="issue === 'noScope' ? 'info' : 'warning'"
        :message="t(issue)"
        show-icon
      />
      <template v-if="stage === 'edit'">
        <fieldset :disabled="busy" class="flex flex-col gap-4">
          <label v-if="kind === 'CREATE'" class="block">
            <span class="block">{{ t('category') }}</span>
            <Select
              v-model:value="form.category"
              class="mt-1 w-full"
              :options="categories"
              :disabled="busy"
            />
          </label>
          <label v-if="kind === 'CREATE' || kind === 'RENAME'" class="block">
            <span class="block">{{ t('name') }}</span>
            <Input
              v-model:value="form.name"
              class="mt-1"
              data-testid="intent-name"
              :maxlength="100"
            />
          </label>
          <label v-if="kind === 'CREATE'" class="block">
            <span class="block">{{ t('code') }}</span>
            <Input
              v-model:value="form.code"
              class="mt-1"
              data-testid="intent-code"
              :maxlength="64"
            />
          </label>
          <label
            v-if="kind === 'CREATE' && form.category === 'BRAND'"
            class="block"
          >
            <span class="block">{{ t('brand') }}</span>
            <Input v-model:value="form.brand" class="mt-1" :maxlength="64" />
          </label>
          <template v-if="leaders && (kind === 'LEADER' || kind === 'CREATE')">
            <p v-if="kind === 'LEADER'">
              {{ t('previous') }} ·
              {{
                row.leaderName || (row.leaderId ? t('failed') : t('noOwner'))
              }}
            </p>
            <label class="block">
              <span class="block">{{ t('leader') }}</span>
              <Select
                ref="leaderSelect"
                v-model:value="form.leader"
                :open="candidateOpen"
                @dropdown-visible-change="candidateOpen = $event"
                data-testid="intent-leader"
                class="mt-1 w-full"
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
            <p class="text-muted-foreground text-xs">{{ t('note') }}</p>
          </template>
          <label v-if="kind === 'MOVE' || kind === 'MERGE'" class="block">
            <span class="block">{{
              t(kind === 'MOVE' ? 'parent' : 'target')
            }}</span>
            <Select
              v-model:value="form.target"
              class="mt-1 w-full"
              data-testid="intent-target"
              show-search
              option-filter-prop="label"
              :disabled="busy"
              :options="destinations"
            />
          </label>
          <Alert
            v-if="kind === 'MERGE' || kind === 'DISABLE'"
            type="warning"
            :message="t('stop')"
            show-icon
          />
          <label class="block">
            <span class="block">{{ t('date') }}</span>
            <Input
              v-model:value="form.date"
              type="date"
              class="mt-1"
              :min="tree.today"
              data-testid="intent-date"
            />
            <small class="text-muted-foreground">{{ t('today') }}</small>
          </label>
          <label class="block">
            <span class="block">{{ t('reason') }}</span>
            <Input.TextArea
              v-model:value="form.reason"
              data-testid="intent-reason"
              :maxlength="500"
              :rows="3"
              class="mt-1"
            />
          </label>
        </fieldset>
      </template>
      <section v-else-if="blocked" data-testid="intent-blocked">
        <Alert
          type="warning"
          :message="decision?.issue || t('blocked')"
          show-icon
        />
        <ul v-if="review?.warnings?.length" class="mt-3 list-disc pl-5">
          <li v-for="(notice, i) in review.warnings" :key="i">{{ notice }}</li>
        </ul>
      </section>
      <template v-else-if="review">
        <Alert
          :type="direct ? 'success' : 'info'"
          :message="t(direct ? 'direct' : 'approval')"
          show-icon
        />
        <dl
          class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-3 rounded-lg border p-4"
        >
          <dt>{{ t('after') }}</dt>
          <dd>
            {{ review.after }}
            <span v-if="kind === 'MERGE' || kind === 'DISABLE'">
              · {{ t('closed') }}
            </span>
          </dd>
          <template v-if="kind === 'MERGE'">
            <dt>{{ t('target') }}</dt>
            <dd>
              {{ destinations.find((n) => n.value === form.target)?.label }}
            </dd>
          </template>
          <template v-if="kind === 'LEADER' || form.leader">
            <dt>{{ t('selected') }}</dt>
            <dd>
              {{
                form.clear
                  ? t('noOwner')
                  : users.find((u) => u.value === form.leader)?.label
              }}
            </dd>
          </template>
          <dt>{{ t('date') }}</dt>
          <dd>{{ form.date }}</dd>
          <dt>{{ t('children') }}</dt>
          <dd>{{ review.descendants }}</dd>
          <dt>{{ t('books') }}</dt>
          <dd>{{ review.books }}</dd>
          <dt>{{ t('reason') }}</dt>
          <dd class="break-words">{{ form.reason }}</dd>
          <template v-if="direct">
            <dt>{{ t('policy') }}</dt>
            <dd>{{ decision?.policyVersion }}</dd>
          </template>
        </dl>
        <label
          v-if="!direct && scope && !receipt && evidence.length > 0"
          class="block"
        >
          <span class="block">{{ t('file') }}</span>
          <Select
            v-model:value="form.file"
            class="mt-1 w-full"
            :disabled="busy || issue === 'unknown'"
            :options="evidence.map((x) => ({ value: x.id, label: x.name }))"
          />
        </label>
        <template v-if="receipt">
          <Alert
            :message="t(stage === 'sent' ? 'sent' : 'drafted')"
            type="success"
            show-icon
          />
          <p v-if="stage === 'submit'">
            {{ t('reviewers') }} · {{ checked?.reviewers?.join(' → ') }}
          </p>
          <p v-else-if="stage === 'drafted'">
            {{ checked?.missing?.join('、') || checked?.issue }} {{ t('info') }}
          </p>
          <RouterLink class="text-primary" to="/app/workbench">
            {{ t('go') }}
          </RouterLink>
        </template>
      </template>
      <div class="mt-2 flex flex-wrap justify-end gap-2 border-t pt-4">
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
      </div>
      <DrawerDiscard
        :open="confirming"
        :unknown="issue === 'unknown'"
        @continue="continueEdit"
        @discard="discard"
      />
    </div>
  </Drawer>
</template>
