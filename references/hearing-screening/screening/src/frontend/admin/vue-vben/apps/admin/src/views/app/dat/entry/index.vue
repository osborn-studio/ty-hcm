<script lang="ts" setup>
import type {
  EntryComboItem,
  EntryGroup,
  EntryModel,
} from '../../_shared/test-entry/helpers';

import type {
  screeningservicev1_SessionComboBinding as Binding,
  screeningservicev1_SubjectRecord as SubjectRecord,
  screeningservicev1_TestResult as TestResult,
  screeningservicev1_UnresolvedItem as UnresolvedItem,
} from '#/api';

import { computed, h, onMounted, reactive, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { Page } from '@vben/common-ui';
import { LucideInfo } from '@vben/icons';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import {
  datJourneyStatusToColor,
  datJourneyStatusToName,
  datMissingReasonList,
  datResultSourceToName,
  fetchDatSessionBinding,
  fetchDatSubject,
  fetchListDatResults,
  fetchTestCombo,
  useBatchSaveDatResults,
  useCompleteDatTest,
} from '#/api';
import { bizErrMsg } from '#/utils/biz-error';

import {
  groupComboItems,
  modelFromResult,
  modelToSaveItem,
  snapshotModels,
  validateEntryItem,
} from '../../_shared/test-entry/helpers';

// 检测录入整页（DAT-03 主场景 S2）：按场次绑定组合分组录入，缺测互斥，
// PTA(COMPUTED) 只读，批量保存（乐观锁/防换绑），完成检测含未处置定位。
const route = useRoute();
const router = useRouter();

const subjectId = computed(() => Number(route.params.id ?? 0));

const subject = ref<SubjectRecord>();
const binding = ref<Binding | undefined>();
const groups = ref<EntryGroup[]>([]);
const resultsByItem = ref<Map<number, TestResult>>(new Map());
const models = reactive<Record<number, EntryModel>>({});
const baseline = ref('');
const unresolved = ref<UnresolvedItem[]>([]);
const highlightId = ref(0);
const loading = ref(false);

const { mutateAsync: batchSave } = useBatchSaveDatResults();
const { mutateAsync: completeTest } = useCompleteDatTest();

// 未保存改动判定（提交失败保留已填内容，PRD §8 可用性）
const dirty = computed(() => snapshotModels(models) !== baseline.value);

// 未绑定组合引导态
const noBinding = computed(
  () => !loading.value && subject.value && !binding.value?.comboId,
);

// ============ 数据加载链 ============

// 整页加载：受试记录（脱敏头）→ 绑定 → 组合结构 + 已录结果
// 注意:结构与模型必须"取齐后原子提交"——中间态渲染(有结构无模型)会使行内 v-model 触达空对象
async function loadAll() {
  if (!subjectId.value || loading.value) return;
  loading.value = true;
  try {
    subject.value = await fetchDatSubject(subjectId.value);
    const code =
      subject.value.activityCode ?? String(route.query.activityCode ?? '');
    const bindResp = await fetchDatSessionBinding(code);
    binding.value = bindResp.binding;
    if (binding.value?.comboId) {
      const combo = await fetchTestCombo({ id: binding.value.comboId });
      const nextGroups = groupComboItems(combo.items ?? []);
      const results = await fetchResultsMap();
      commitState(nextGroups, results);
    }
  } finally {
    loading.value = false;
  }
}

// 已录结果重载（保存后重取：PTA 重算值呈现；结构不变仅刷新结果与模型基线）
async function reloadResults() {
  commitState(groups.value, await fetchResultsMap());
}

// 拉取已录结果并按条目索引
async function fetchResultsMap(): Promise<Map<number, TestResult>> {
  const resp = await fetchListDatResults(subjectId.value);
  const map = new Map<number, TestResult>();
  for (const row of resp.items ?? []) {
    map.set(row.itemId ?? 0, row);
  }
  return map;
}

// 结构+结果+模型 同步原子提交（无 await 间隙,杜绝中间态渲染）
function commitState(
  nextGroups: EntryGroup[],
  results: Map<number, TestResult>,
) {
  for (const key of Object.keys(models)) {
    delete models[Number(key)];
  }
  for (const g of nextGroups) {
    for (const def of g.items) {
      const itemId = def.item?.id ?? 0;
      if (!itemId || isComputed(def)) continue;
      models[itemId] = modelFromResult(results.get(itemId));
    }
  }
  resultsByItem.value = results;
  groups.value = nextGroups;
  baseline.value = snapshotModels(models);
}

// ============ 条目辅助 ============

function isComputed(def: EntryComboItem): boolean {
  return def.item?.entryMode === 'COMPUTED';
}

// 行编辑模型安全访问（兜底空对象:模型未就绪的瞬时渲染不触达 undefined）
const EMPTY_MODEL: EntryModel = { isMissing: false, missingNote: '' };
function model(def: EntryComboItem): EntryModel {
  return models[def.item?.id ?? 0] ?? EMPTY_MODEL;
}

// 已录结果行（来源标签/设备留痕/PTA 展示值）
function resultOf(def: EntryComboItem): TestResult | undefined {
  return resultsByItem.value.get(def.item?.id ?? 0);
}

// PTA 只读展示值（任一频缺测置空口径由服务端保证）
function computedDisplay(def: EntryComboItem): string {
  const row = resultOf(def);
  if (row?.valueNum !== undefined && row?.valueNum !== null) {
    return String(row.valueNum);
  }
  return '—';
}

// 设备留痕 tooltip 文案（AC-20"可查"形态）
function deviceTrace(def: EntryComboItem): string {
  const row = resultOf(def);
  if (!row) return '';
  const parts: string[] = [];
  if (row.deviceValueNum !== undefined && row.deviceValueNum !== null) {
    parts.push(`${$t('page.dat.entry.deviceTrace')}: ${row.deviceValueNum}`);
  } else if (row.deviceValueStr) {
    parts.push(`${$t('page.dat.entry.deviceTrace')}: ${row.deviceValueStr}`);
  }
  if (row.deviceMeasuredAt) {
    parts.push(`${$t('page.dat.entry.measuredAt')}: ${row.deviceMeasuredAt}`);
  }
  return parts.join('｜');
}

// 缺测开关联动：开启清值，关闭清原因（值与缺测互斥）
function handleMissingToggle(itemId: number, checked: boolean) {
  const m = models[itemId];
  if (!m) return;
  m.isMissing = checked;
  if (checked) {
    m.valueNum = undefined;
    m.valueStr = undefined;
  } else {
    m.missingReason = undefined;
    m.missingNote = '';
  }
}

// ============ 保存与完成检测 ============

// 逐条目前端校验（镜像服务端矩阵；首错定位高亮）
function validateAll(): boolean {
  for (const g of groups.value) {
    for (const def of g.items) {
      const itemId = def.item?.id ?? 0;
      const m = models[itemId];
      if (!m || isComputed(def)) continue;
      const err = validateEntryItem(def, m);
      if (err) {
        notification.error({ message: err });
        locateItem(itemId);
        return false;
      }
    }
  }
  return true;
}

// 保存：仅提交有改动的条目（diff 基线）
async function handleSave() {
  if (!validateAll()) return;
  const base = JSON.parse(baseline.value || '{}') as Record<string, EntryModel>;
  const items = Object.entries(models)
    .filter(([id, m]) => JSON.stringify(m) !== JSON.stringify(base[id]))
    .map(([id, m]) => modelToSaveItem(Number(id), m));
  if (items.length === 0) {
    notification.info({ message: $t('page.dat.entry.noChange') });
    return;
  }
  try {
    const resp = await batchSave({
      comboId: binding.value?.comboId ?? 0,
      items,
      lockVersion: subject.value?.lockVersion ?? 0,
      subjectId: subjectId.value,
    });
    // 用响应刷新版本与状态（首条落库推进 TESTING）
    if (subject.value) {
      subject.value.lockVersion = resp.lockVersion;
      subject.value.journeyStatus = resp.journeyStatus;
    }
    unresolved.value = [];
    notification.success({ message: $t('page.dat.entry.saveSuccess') });
    await reloadResults();
  } catch (error: any) {
    // 400 校验（含条目名）/409 版本冲突或组合变更：文案直出；409 重载全页数据
    notification.error({
      message: bizErrMsg(error, $t('ui.notification.update_failed')),
    });
    if (String(error?.code) === '409' || error?.reason === 'CONFLICT') {
      await loadAll();
    }
  }
}

// 完成检测（幂等；未处置返回清单逐条定位）
async function handleComplete() {
  if (dirty.value) {
    notification.warning({ message: $t('page.dat.entry.unsavedTip') });
    return;
  }
  try {
    const resp = await completeTest({
      id: subjectId.value,
      lockVersion: subject.value?.lockVersion ?? 0,
    });
    if (resp.completed) {
      unresolved.value = [];
      if (subject.value) {
        subject.value.journeyStatus = resp.journeyStatus;
        subject.value.screenedAt = resp.screenedAt;
        subject.value.lockVersion = resp.lockVersion;
      }
      notification.success({ message: $t('page.dat.entry.completeSuccess') });
    } else {
      unresolved.value = resp.unresolved ?? [];
      notification.warning({ message: $t('page.dat.entry.unresolvedTitle') });
    }
  } catch (error: any) {
    notification.error({
      message: bizErrMsg(error, $t('ui.notification.update_failed')),
    });
  }
}

// 未处置条目定位（滚动 + 高亮 2s）
function locateItem(itemId: number) {
  highlightId.value = itemId;
  document
    .querySelector(`#dat-entry-item-${itemId}`)
    ?.scrollIntoView({ behavior: 'smooth', block: 'center' });
  setTimeout(() => {
    if (highlightId.value === itemId) highlightId.value = 0;
  }, 2000);
}

// 返回受试记录列表：回传当前场次 activityCode，列表页据此定位到刚操作的场次（而非默认最近场次）
function handleBack() {
  // 与 loadAll 取同源的场次编码：优先受试记录归属场次，其次路由 query
  const code =
    subject.value?.activityCode ?? String(route.query.activityCode ?? '');
  router.push({
    name: 'DatSubjectManagement',
    query: code ? { activityCode: code } : undefined,
  });
}

// keepAlive 复用下切换不同受试记录时重载（仅 id 变化触发,避免与 onMounted 并发双载）
watch(
  () => route.params.id,
  (next, prev) => {
    if (route.name === 'DatTestEntry' && next && next !== prev) loadAll();
  },
);

onMounted(loadAll);
</script>

<template>
  <Page auto-content-height content-class="overflow-auto">
    <a-spin :spinning="loading">
      <!-- 页头信息条：编号/姓名(脱敏)/状态/筛查时间 + 返回 -->
      <div class="mb-3 flex flex-wrap items-center gap-2">
        <a-button type="link" @click="handleBack">
          {{ $t('page.dat.entry.back') }}
        </a-button>
        <a-divider type="vertical" />
        <span class="font-semibold">{{ subject?.subjectNo }}</span>
        <span>{{ subject?.name || $t('page.dat.pendingFill') }}</span>
        <a-tag :color="datJourneyStatusToColor(subject?.journeyStatus)">
          {{ datJourneyStatusToName(subject?.journeyStatus) }}
        </a-tag>
        <span v-if="subject?.screenedAt" class="text-sm text-gray-500">
          {{ $t('page.dat.screenedAt') }}: {{ subject.screenedAt }}
        </span>
      </div>

      <!-- 未绑定组合引导态（PRD §5.3 前置条件） -->
      <a-alert
        v-if="noBinding"
        :message="$t('page.dat.entry.noBinding')"
        class="mb-3"
        show-icon
        type="warning"
      >
        <template #action>
          <a-button size="small" type="primary" @click="handleBack">
            {{ $t('page.dat.entry.gotoBind') }}
          </a-button>
        </template>
      </a-alert>

      <!-- 未处置条目清单（完成检测被拒时逐条定位） -->
      <a-alert
        v-if="unresolved.length > 0"
        :message="$t('page.dat.entry.unresolvedTitle')"
        class="mb-3"
        show-icon
        type="error"
      >
        <template #description>
          <a-space wrap>
            <a-button
              v-for="u in unresolved"
              :key="u.itemId"
              size="small"
              @click="locateItem(u.itemId ?? 0)"
            >
              {{ u.itemName }}
            </a-button>
          </a-space>
        </template>
      </a-alert>

      <!-- 分组录入卡片（组合挂载序） -->
      <a-card
        v-for="g in groups"
        :key="g.typeName"
        :title="g.typeName"
        class="mb-3"
        size="small"
      >
        <div
          v-for="def in g.items"
          :id="`dat-entry-item-${def.item?.id}`"
          :key="def.item?.id"
          class="flex flex-wrap items-center gap-2 border-b px-1 py-2 last:border-b-0"
          :class="[
            highlightId === def.item?.id ? 'bg-red-100 dark:bg-red-900' : '',
          ]"
        >
          <span class="w-44">{{ def.item?.name }}</span>
          <!-- COMPUTED(PTA)：只读展示 -->
          <template v-if="isComputed(def)">
            <span class="w-40 font-semibold">{{ computedDisplay(def) }}</span>
            <a-tag color="purple">{{ $t('page.dat.entry.computedTag') }}</a-tag>
          </template>
          <template v-else>
            <!-- 控件矩阵：NUMBER/ENUM/TEXT -->
            <a-input-number
              v-if="def.item?.dataType === 'NUMBER'"
              v-model:value="model(def).valueNum"
              :addon-after="def.item?.unit || undefined"
              :disabled="model(def).isMissing"
              :max="def.item?.valueMax"
              :min="def.item?.valueMin"
              :precision="def.item?.decimals ?? 0"
              class="w-40"
            />
            <a-select
              v-else-if="def.item?.dataType === 'ENUM'"
              v-model:value="model(def).valueStr"
              :disabled="model(def).isMissing"
              :options="
                (def.item?.enumOptions ?? []).map((o) => ({
                  label: o.label,
                  value: o.value,
                }))
              "
              allow-clear
              class="w-40"
            />
            <a-input
              v-else
              v-model:value="model(def).valueStr"
              :disabled="model(def).isMissing"
              :maxlength="def.item?.textMaxLen ?? 200"
              allow-clear
              class="w-40"
            />
            <!-- 缺测开关 + 原因/备注（值与缺测互斥） -->
            <span class="text-sm">{{ $t('page.dat.entry.missing') }}</span>
            <a-switch
              :checked="model(def).isMissing"
              size="small"
              @change="(v: any) => handleMissingToggle(def.item?.id ?? 0, !!v)"
            />
            <template v-if="model(def).isMissing">
              <a-select
                v-model:value="model(def).missingReason"
                :options="datMissingReasonList"
                :placeholder="$t('page.dat.entry.missingReason')"
                class="w-32"
              />
              <a-input
                v-if="model(def).missingReason === 'OTHER'"
                v-model:value="model(def).missingNote"
                :maxlength="200"
                :placeholder="$t('page.dat.entry.missingNotePlaceholder')"
                class="w-56"
              />
            </template>
            <!-- 来源标签 + 设备留痕（人工修正后设备原始值仍可查） -->
            <a-tag v-if="resultOf(def)?.source">
              {{ datResultSourceToName(resultOf(def)?.source) }}
            </a-tag>
            <a-tooltip v-if="deviceTrace(def)" :title="deviceTrace(def)">
              <a-button :icon="h(LucideInfo)" size="small" type="link" />
            </a-tooltip>
          </template>
        </div>
      </a-card>

      <!-- 页尾动作：保存 / 完成检测 -->
      <div v-if="groups.length > 0" class="mb-6 flex items-center gap-3">
        <a-button type="primary" @click="handleSave">
          {{ $t('page.dat.entry.save') }}
        </a-button>
        <a-popconfirm
          :cancel-text="$t('ui.button.cancel')"
          :ok-text="$t('ui.button.ok')"
          :title="$t('page.dat.entry.completeConfirm')"
          @confirm="handleComplete"
        >
          <a-button>{{ $t('page.dat.entry.complete') }}</a-button>
        </a-popconfirm>
        <span v-if="dirty" class="text-sm text-orange-500">
          {{ $t('page.dat.entry.unsavedTip') }}
        </span>
      </div>
    </a-spin>
  </Page>
</template>
