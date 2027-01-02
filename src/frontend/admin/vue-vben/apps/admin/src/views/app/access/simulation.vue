<script setup lang="ts">
// 只读模拟没有登录切换、授权保存或真实访问入口。只展示审计结果。
import type {
  AccessDecision,
  AccessPanel,
} from '#/api/composables/enterprise-access';

import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue';

import { $t, useI18n } from '@vben/locales';

import { Button, Input, Select } from 'ant-design-vue';

import { enterpriseAccess } from '#/api/composables/enterprise-access';
import { OsFacts, OsNotice, OsState, OsStatus } from '#/components/os';

import { zoneLabel } from '../presentation';
import AccessOrigin from './access-origin.vue';
import Dimensions from './dimensions.vue';
import { instant, localZone } from './direct';
import { caseState, timeText } from './display';
import { messages } from './messages';

const props = defineProps<{ panel: AccessPanel }>();
const emit = defineEmits<{ denied: [] }>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
// 与本机时间输入使用同一时区，按当前界面语言解释。
const inputZone = computed(() =>
  zoneLabel(localZone, locale?.value ?? 'zh-CN'),
);
const selected = ref<string>();
const at = ref('');
const decision = shallowRef<AccessDecision>();
const busy = ref(false);
const error = ref('');
let version = 0;
const entry = computed(() =>
  props.panel.cases?.find((row) => row.id === selected.value),
);
const item = computed(() =>
  props.panel.catalog?.items?.find((row) => row.id === entry.value?.itemId),
);
// 案例行只含业务日、账套时区和单据状态。
const caseLine = computed(() =>
  [
    entry.value?.day,
    zoneLabel(props.panel.timeZone ?? '', locale?.value ?? 'zh-CN'),
    caseState(entry.value?.state, t('hcm.personal.pending')),
  ]
    .filter(Boolean)
    .join(' · '),
);
const reasons = new Set([
  'ALLOWED',
  'EXPLICIT_DENY',
  'INVALID_REQUEST',
  'NO_COMPLETE_GRANT',
  'SELF_REVIEW',
]);

// 结论下面的核验时刻和审计号，审计号用于以后查这次模拟。
const details = computed(() => [
  {
    key: 'at',
    label: t('at'),
    value: timeText(decision.value?.at, locale?.value),
  },
  { key: 'audit', label: t('audit'), value: decision.value?.auditId },
]);

// 条件变化时立即撤下旧结论，迟到的响应不能重新显示。
function clear() {
  version++;
  decision.value = undefined;
  error.value = '';
  busy.value = false;
}
watch([at, selected, () => props.panel], clear);
onBeforeUnmount(clear);

// 仅核准的公开判定码和有审计依据的答复可以展示。
function show(result: AccessDecision) {
  if (
    !result.auditId ||
    !result.reason ||
    !reasons.has(result.reason) ||
    !!result.allowed !== (result.reason === 'ALLOWED')
  ) {
    error.value = 'unknown';
    return;
  }
  decision.value = result;
}

// 核验时间可省略，目标仅用服务器确认的本次用户和核准案例。
async function simulate() {
  if (busy.value) return;
  clear();
  const current = version;
  const caseId = entry.value?.id;
  const when = instant(at.value);
  if (!caseId || (at.value && !when)) return void (error.value = 'invalidCase');
  busy.value = true;
  try {
    const result = await enterpriseAccess.Simulate({
      userId: props.panel.userId,
      caseId,
      at: when,
    });
    if (current === version) show(result);
  } catch (error_) {
    if (current !== version) return;
    const code = Number((error_ as { code?: number })?.code);
    if ([401, 403].includes(code)) emit('denied');
    else error.value = code === 409 ? 'stale' : 'unknown';
  } finally {
    if (current === version) busy.value = false;
  }
}
</script>
<template>
  <section class="access-block space-y-4">
    <h3>{{ t('simulation') }}</h3>
    <p class="access-hint">{{ t('explain') }}</p>
    <template v-if="panel.cases?.length">
      <label class="access-field">
        <span>{{ t('case') }}</span>
        <Select
          v-model:value="selected"
          data-testid="simulation-case"
          class="w-full"
          :placeholder="t('select')"
          :options="
            panel.cases.map((row) => ({
              value: row.id,
              label: [row.title, row.day].filter(Boolean).join(' · '),
            }))
          "
        />
      </label>
      <label class="access-field">
        <span>{{ t('at') }} · {{ inputZone }}</span>
        <Input
          v-model:value="at"
          type="datetime-local"
          step="1"
          data-testid="simulation-at"
        />
        <span class="access-hint">{{ t(at ? 'forecast' : 'now') }}</span>
      </label>
      <div v-if="entry">
        <p class="m-0">{{ caseLine }}</p>
        <Dimensions
          :item="item"
          :ids="entry.objectId ? [entry.objectId] : []"
        />
      </div>
      <Button
        :disabled="!entry"
        :loading="busy"
        data-testid="simulation-run"
        @click="simulate"
      >
        {{ t('run') }}
      </Button>
    </template>
    <OsState v-else :title="$t('osAccess.access.noCases')" kind="empty" />
    <OsNotice v-if="error" role="alert">{{ t(error) }}</OsNotice>
    <!-- 不显示任意错误正文或未知响应字段。 -->
    <div
      v-if="decision"
      :aria-label="$t('osAccess.access.outcome')"
      class="access-box space-y-3"
      data-testid="simulation-result"
      role="status"
    >
      <!-- 不允许是正常结论，不是出错，所以不标红。 -->
      <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
        <OsStatus :kind="decision.allowed ? 'good' : 'note'">
          {{ t(decision.allowed ? 'allowed' : 'rejected') }}
        </OsStatus>
        <span>{{ t(decision.reason || 'unknown') }}</span>
      </div>
      <OsFacts :rows="details" />
      <div v-if="decision.origin">
        <strong>{{ t('source') }}</strong>
        <AccessOrigin :origin="decision.origin" :panel="panel" />
      </div>
    </div>
  </section>
</template>
<style scoped src="./access.css"></style>
