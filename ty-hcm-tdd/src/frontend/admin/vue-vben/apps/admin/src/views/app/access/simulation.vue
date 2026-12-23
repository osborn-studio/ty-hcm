<script setup lang="ts">
// 只读模拟没有登录切换、授权保存或真实访问入口。只展示审计结果。
import type {
  AccessDecision,
  AccessPanel,
} from '#/api/composables/enterprise-access';

import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue';

import { useI18n } from '@vben/locales';

import { Alert, Button, Input, Select, Tag } from 'ant-design-vue';

import { enterpriseAccess } from '#/api/composables/enterprise-access';

import { zoneLabel } from '../presentation';
import AccessOrigin from './access-origin.vue';
import Dimensions from './dimensions.vue';
import { instant, localZone, timeLabel } from './direct';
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
// 后端对无状态事项固定回填 STATELESS（accesscase.Case.state），它不是业务状态，不进入普通展示。
const STATELESS = 'STATELESS';
// 有状态案例的 state 只有目录标识符（scopecatalog.validIdentifier），没有展示名。
const identifier = /^[\w.-]+$/u;
// 普通模拟只展示可读状态：仅有编码时提示待核对，保留存在状态限制的事实而不裸显编码。
function stateLabel(state?: string) {
  if (!state || state === STATELESS) return '';
  return identifier.test(state) ? t('hcm.personal.pending') : state;
}
// 案例行只含业务日、账套时区和单据状态。
const caseLine = computed(() =>
  [
    entry.value?.day,
    zoneLabel(props.panel.timeZone ?? '', locale?.value ?? 'zh-CN'),
    stateLabel(entry.value?.state),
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
  <section class="space-y-3 border-t pt-4">
    <h3 class="font-semibold">{{ t('simulation') }}</h3>
    <p class="text-muted-foreground text-sm">{{ t('explain') }}</p>
    <template v-if="panel.cases?.length">
      <div class="grid gap-3 sm:grid-cols-2">
        <label>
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
        <label>
          <span>{{ t('at') }} · {{ inputZone }}</span>
          <Input
            v-model:value="at"
            type="datetime-local"
            step="1"
            data-testid="simulation-at"
          />
          <span class="text-muted-foreground text-xs">{{
            t(at ? 'forecast' : 'now')
          }}</span>
        </label>
      </div>
      <template v-if="entry">
        <p>{{ caseLine }}</p>
        <Dimensions
          :item="item"
          :ids="entry.objectId ? [entry.objectId] : []"
        />
      </template>
      <Button
        :disabled="!entry"
        :loading="busy"
        data-testid="simulation-run"
        @click="simulate"
      >
        {{ t('run') }}
      </Button>
    </template>
    <p v-else class="text-muted-foreground">{{ t('noRows') }}</p>
    <Alert v-if="error" :message="t(error)" type="warning" show-icon />
    <!-- 不显示任意错误正文或未知响应字段。 -->
    <div
      v-if="decision"
      data-testid="simulation-result"
      class="space-y-2 rounded-md border p-3"
    >
      <p>
        <Tag :color="decision.allowed ? 'green' : 'red'">
          {{ t(decision.allowed ? 'allowed' : 'rejected') }}
        </Tag>
        <span>{{ t(decision.reason || 'unknown') }}</span>
      </p>
      <p>{{ t('at') }} · {{ timeLabel(decision.at, locale) }}</p>
      <template v-if="decision.origin">
        <strong>{{ t('source') }}</strong>
        <AccessOrigin :origin="decision.origin" :panel="panel" />
      </template>
      <details>
        <summary>{{ t('audit') }}</summary>
        {{ decision.auditId }}
      </details>
    </div>
  </section>
</template>
