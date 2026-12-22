<script setup lang="ts">
// 直授与角色成员分配分别保存。先按原请求核对影响，确认前不会写入授权。
import type {
  AccessPanel,
  DirectChange,
  DirectRecord,
} from '#/api/composables/enterprise-access';

import { computed, onBeforeUnmount, ref, watch } from 'vue';

import { useI18n } from '@vben/locales';

import { Alert, Button, Input, Select, Tag } from 'ant-design-vue';

import { enterpriseAccess } from '#/api/composables/enterprise-access';

import { useReview } from '../permission/role/review';
import { zoneLabel } from '../presentation';
import Dimensions from './dimensions.vue';
import {
  directChange,
  initialGrant,
  localZone,
  revocable,
  timeLabel,
} from './direct';
import { messages } from './messages';

const props = defineProps<{ panel: AccessPanel; writable: boolean }>();
const emit = defineEmits<{
  denied: [];
  pending: [value: boolean];
  saved: [];
}>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
// 与本机时间输入使用同一时区，按当前界面语言解释。
const inputZone = computed(() =>
  zoneLabel(localZone, locale?.value ?? 'zh-CN'),
);
const form = ref(initialGrant());
const item = computed(() =>
  props.panel.catalog?.items?.find((row) => row.id === form.value.itemId),
);
const record = computed(() =>
  props.panel.direct?.find((row) => row.id === form.value.recordId),
);
// 事项切换后清除上一项选中的对象，防止同名对象被默认沿用。
watch(
  () => form.value.itemId,
  () => {
    form.value.objectId = '';
  },
);

// 直授批准签名包含原快照版本，预览响应不能替换原版本。
async function prepare(input: DirectChange) {
  const result = await enterpriseAccess.PreviewDirect(input);
  const checked =
    result.action === input.action && !!result.objectName && !!result.itemName;
  return { ...result, checked, guardVersion: input.guardVersion };
}
const { busy, clear, confirm, impact, issue, preview } = useReview({
  preview: prepare,
  apply: enterpriseAccess.ApplyDirect,
  valid: (result) => result.checked,
  denied: () => emit('denied'),
  saved: () => emit('saved'),
});
watch(busy, (value) => emit('pending', value), { flush: 'sync' });
onBeforeUnmount(() => clear());

// 撤销必须重新填写原因，不能沿用尚未保存的草稿。
function choose(target?: DirectRecord) {
  if (busy.value || impact.value || !props.writable || issue.value === 'stale')
    return;
  clear();
  form.value = initialGrant();
  if (target?.id && revocable(target)) {
    form.value.action = 'REVOKE';
    form.value.recordId = target.id;
  }
}

// 核准事项和对象由只读目录校验，预览后冻结全部字段。
function next() {
  if (!props.writable || busy.value || impact.value) return;
  const request = directChange(props.panel, form.value);
  if (!request) {
    issue.value = 'invalid';
    return;
  }
  void preview(request);
}
</script>

<template>
  <section class="space-y-3">
    <h3 class="font-semibold">{{ t('record') }}</h3>
    <p v-if="!panel.direct?.length" class="text-muted-foreground">
      {{ t('noRows') }}
    </p>
    <article
      v-for="entry in panel.direct"
      :key="entry.id"
      class="space-y-1 border-b pb-2 text-sm"
      data-testid="direct-record"
    >
      <div class="flex flex-wrap items-center gap-1">
        <Tag :color="entry.effect === 'DENY' ? 'red' : 'blue'">
          {{ t(entry.effect || 'unknown') }}
        </Tag>
        {{ entry.itemName }} · {{ entry.objectName }} ·
        {{ t(entry.status || 'unknown') }}
        <Button
          v-if="writable && revocable(entry) && !impact"
          type="link"
          size="small"
          danger
          data-testid="direct-revoke"
          :disabled="busy || issue === 'stale'"
          @click="choose(entry)"
        >
          {{ t('REVOKE') }}
        </Button>
      </div>
      <p>
        {{ timeLabel(entry.from, locale) }} –
        {{ timeLabel(entry.until, locale) }}
      </p>
      <p>
        {{ t('dates') }} · {{ entry.dateFrom || '—' }} –
        {{ entry.dateTo || '—' }} ·
        {{ zoneLabel(panel.timeZone ?? '', locale ?? 'zh-CN') }}
      </p>
      <p class="break-words">{{ t('reason') }} · {{ entry.reason }}</p>
      <p v-if="entry.revokedAt">
        {{ t(entry.status === 'REVOKED' ? 'REVOKED' : 'scheduled') }} ·
        {{ timeLabel(entry.revokedAt, locale) }} ·
        {{ entry.revokeReason }}
      </p>
    </article>
    <Alert v-if="!writable" :message="t('self')" type="info" />
    <template v-else>
      <!-- 个人允许与明确拒绝均只能选择一条核准事项、一个对象。 -->
      <fieldset
        v-if="!impact"
        class="space-y-3"
        :disabled="busy || issue === 'stale'"
      >
        <h3 class="font-semibold">{{ t('direct') }}</h3>
        <div v-if="record" class="space-y-2">
          <p>
            {{ t('REVOKE') }} · {{ record.itemName }} ·
            {{ record.objectName }}
          </p>
          <Alert show-icon type="warning" :message="t('revokeNote')" />
          <label class="block">
            <span>{{ t('revokeTime') }} · {{ inputZone }}</span>
            <Input
              v-model:value="form.revokeAt"
              type="datetime-local"
              data-testid="direct-revoke-at"
            />
          </label>
          <Button data-testid="direct-cancel" @click="choose()">
            {{ t('cancel') }}
          </Button>
        </div>
        <template v-else>
          <div class="grid gap-3 sm:grid-cols-3">
            <label>
              <span>{{ t('mode') }}</span>
              <Select
                v-model:value="form.action"
                data-testid="direct-action"
                class="w-full"
                :disabled="busy || issue === 'stale'"
                :options="
                  ['GRANT', 'DENY'].map((value) => ({ label: t(value), value }))
                "
              />
            </label>
            <label>
              <span>{{ t('item') }}</span>
              <Select
                v-model:value="form.itemId"
                data-testid="direct-item"
                class="w-full"
                :disabled="busy || issue === 'stale'"
                :options="
                  panel.catalog?.items?.map((row) => ({
                    label: row.name,
                    value: row.id,
                  }))
                "
              />
            </label>
            <label>
              <span>{{ t('object') }}</span>
              <Select
                v-model:value="form.objectId"
                data-testid="direct-object"
                class="w-full"
                :disabled="!item || busy || issue === 'stale'"
                :options="
                  item?.objects?.map((row) => ({
                    label: [row.name, row.group].filter(Boolean).join(' · '),
                    value: row.id,
                  }))
                "
              />
            </label>
          </div>
          <Dimensions :item="item" :ids="[form.objectId]" />
          <Alert
            v-if="form.action === 'DENY'"
            :message="t('denyNote')"
            type="warning"
            show-icon
          />
          <!-- 时刻和按账套日历核验的业务日分别输入。 -->
          <div class="grid gap-3 sm:grid-cols-2">
            <label>
              <span>{{ t('from') }} · {{ inputZone }}</span>
              <Input
                v-model:value="form.from"
                data-testid="direct-from"
                type="datetime-local"
                step="1"
              />
              <span class="text-muted-foreground text-xs">{{
                t('today')
              }}</span>
            </label>
            <label>
              <span>{{ t('until') }} · {{ inputZone }}</span>
              <Input
                v-model:value="form.until"
                data-testid="direct-until"
                required
                type="datetime-local"
                step="1"
              />
            </label>
          </div>
          <p>
            {{ t('dates') }} ·
            {{ zoneLabel(panel.timeZone ?? '', locale ?? 'zh-CN') }}
          </p>
          <div class="grid gap-3 sm:grid-cols-2">
            <label>
              <span>{{ t('dateFrom') }}</span>
              <Input
                v-model:value="form.dateFrom"
                data-testid="direct-date-from"
                type="date"
                required
            /></label>
            <label>
              <span>{{ t('dateTo') }}</span>
              <Input
                v-model:value="form.dateTo"
                data-testid="direct-date-to"
                type="date"
                required
            /></label>
          </div>
        </template>
        <label class="block">
          <span>{{ t('reason') }}</span>
          <Input
            v-model:value="form.reason"
            data-testid="direct-reason"
            required
            :maxlength="500"
        /></label>
      </fieldset>
      <!-- 预览和模拟独立展示，确认仍发送原文。 -->
      <section
        v-else-if="impact.checked"
        data-testid="direct-impact"
        class="space-y-2 rounded-md border p-3"
      >
        <h3 class="font-semibold">{{ t('impact') }} · {{ t(form.action) }}</h3>
        <p>
          {{ impact.itemName }} · {{ impact.objectName }} ·
          {{ t(impact.effect || 'unknown') }}
        </p>
        <p v-if="record">
          {{ t('revokeTime') }} ·
          {{ impact.from ? timeLabel(impact.from, locale) : t('immediately') }}
        </p>
        <p v-else>
          {{ impact.from ? timeLabel(impact.from, locale) : t('immediately') }}
          –
          {{ timeLabel(impact.until, locale) }}
        </p>
        <p v-if="!record">
          {{ t('dates') }} · {{ form.dateFrom }} – {{ form.dateTo }} ·
          {{ zoneLabel(panel.timeZone ?? '', locale ?? 'zh-CN') }}
        </p>
        <p>
          {{ t('affected') }} {{ impact.affected ?? '0' }} · {{ t('tasks') }}
          {{ impact.tasks ?? '0' }}
        </p>
        <p>{{ t('reason') }} · {{ form.reason }}</p>
      </section>
      <Alert v-if="issue" show-icon type="error" :message="t(issue)" />
      <div class="flex justify-end gap-2">
        <Button
          v-if="!impact"
          data-testid="direct-preview"
          type="primary"
          :loading="busy"
          :disabled="issue === 'stale'"
          @click="next"
        >
          {{ t('preview') }}
        </Button>
        <Button
          v-if="impact && !issue"
          :disabled="busy"
          data-testid="direct-back"
          @click="clear()"
        >
          {{ t('back') }}
        </Button>
        <Button
          v-if="impact?.checked"
          data-testid="direct-confirm"
          :loading="busy"
          type="primary"
          @click="confirm()"
        >
          {{ t('confirm') }}
        </Button>
      </div>
    </template>
  </section>
</template>
