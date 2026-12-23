<script lang="ts" setup>
import type { UseQueryOptions } from '@tanstack/vue-query';

import type { questionnaireservicev1_ScoringPreviewResponse } from '#/api';

import { computed, h, nextTick, reactive, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { LucideTrash2 } from '@vben/icons';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import {
  fetchQuestionnaire,
  useScoringPreview,
  useUpdateQuestionnaire,
} from '#/api';

// 计分等级：code/name/min~max/color/advice，maxScore 末段可为 null
interface ScoringLevel {
  advice: string;
  code: string;
  color: string;
  maxScore: null | number;
  minScore: null | number;
  name: string;
}

// 计分规则：enabled 开关 + algorithm（固定 weighted-sum）+ levels 列表
interface ScoringRules {
  algorithm: string;
  enabled: boolean;
  levels: ScoringLevel[];
}

// 默认三档等级（启用计分且无等级时注入）
const DEFAULT_LEVELS: ScoringLevel[] = [
  {
    code: 'healthy',
    name: '健康',
    color: '#52c41a',
    minScore: 0,
    maxScore: 5,
    advice: '状态良好，保持当前习惯。',
  },
  {
    code: 'at_risk',
    name: '临界',
    color: '#faad14',
    minScore: 6,
    maxScore: 10,
    advice: '存在风险因素，建议关注。',
  },
  {
    code: 'abnormal',
    name: '异常',
    color: '#ff4d4f',
    minScore: 11,
    maxScore: null,
    advice: '建议尽快就医评估。',
  },
];

const questionnaireId = ref(0);
// 乐观锁版本号(从详情回带,提交时随 scoringRules 一起回传,避免 stale lock_version)
const lockVersion = ref(0);
const isLocked = ref(false);
const loading = ref(false);
const data = ref<{ locked?: boolean; questionnaireId?: number }>({});

const rules = reactive<ScoringRules>({
  enabled: false,
  algorithm: 'weighted-sum',
  levels: [],
});

const { mutateAsync: updateQuestionnaire } = useUpdateQuestionnaire();

// 预览：reactive 请求对象供 vue-query 追踪 id；enabled 由按钮触发
const previewReq = reactive<{ id: number }>({ id: 0 });
const wantPreview = ref(false);
// vue-query v5 enabled 类型摩擦：按 0010 usage-drawer 解法用 as 收敛
const previewOptions = {
  enabled: wantPreview,
} as UseQueryOptions<questionnaireservicev1_ScoringPreviewResponse, Error>;
const { data: previewData, isFetching: previewLoading } = useScoringPreview(
  previewReq,
  previewOptions,
);

const getTitle = computed(() => $t('page.que.scoring.title'));

const levelColumns = computed(() => [
  { title: $t('page.que.scoring.colCode'), dataIndex: 'code', width: 110 },
  { title: $t('page.que.scoring.colName'), dataIndex: 'name', width: 110 },
  { title: $t('page.que.scoring.colMin'), dataIndex: 'minScore', width: 90 },
  { title: $t('page.que.scoring.colMax'), dataIndex: 'maxScore', width: 90 },
  { title: $t('page.que.scoring.colColor'), dataIndex: 'color', width: 150 },
  { title: $t('page.que.scoring.colAdvice'), dataIndex: 'advice' },
  {
    title: $t('page.que.scoring.colAction'),
    dataIndex: 'action',
    width: 70,
    fixed: 'right' as const,
  },
]);

const previewLevels = computed(
  () =>
    (
      previewData.value as
        | questionnaireservicev1_ScoringPreviewResponse
        | undefined
    )?.levels ?? [],
);
const previewMax = computed(
  () =>
    (
      previewData.value as
        | questionnaireservicev1_ScoringPreviewResponse
        | undefined
    )?.maxPossibleScore,
);
const previewWarning = computed(
  () =>
    (
      previewData.value as
        | questionnaireservicev1_ScoringPreviewResponse
        | undefined
    )?.warning,
);

// 解析 scoringRules JSON 字符串（容错回退默认空规则）
function parseRules(raw?: null | string): ScoringRules {
  const fallback: ScoringRules = {
    enabled: false,
    algorithm: 'weighted-sum',
    levels: [],
  };
  if (!raw) return fallback;
  try {
    const obj = JSON.parse(raw) as Partial<ScoringRules>;
    return {
      enabled: !!obj.enabled,
      algorithm: obj.algorithm ?? 'weighted-sum',
      levels: Array.isArray(obj.levels) ? (obj.levels as ScoringLevel[]) : [],
    };
  } catch {
    return fallback;
  }
}

// 拉取问卷详情并回填计分规则
async function loadRules() {
  if (!questionnaireId.value) return;
  loading.value = true;
  try {
    const detail = await fetchQuestionnaire({ id: questionnaireId.value });
    // 同步最新乐观锁版本号(409 退避重拉后也要刷新,供下次提交比对)
    lockVersion.value = detail?.data?.lockVersion ?? 0;
    const parsed = parseRules(detail?.data?.scoringRules);
    rules.enabled = parsed.enabled;
    rules.algorithm = parsed.algorithm;
    rules.levels = parsed.levels;
  } finally {
    loading.value = false;
  }
}

function handleEnabledChange(checked: boolean) {
  rules.enabled = checked;
  if (checked && rules.levels.length === 0) {
    rules.levels = DEFAULT_LEVELS.map((l) => ({ ...l }));
  }
}

function addLevel() {
  rules.levels.push({
    code: `level_${rules.levels.length + 1}`,
    name: '',
    color: '#8C8C8C',
    minScore: 0,
    maxScore: null,
    advice: '',
  });
}

function removeLevel(index: number) {
  rules.levels.splice(index, 1);
}

async function handlePreview() {
  // 先关后开触发 vue-query 重新拉取（AC-12）
  wantPreview.value = false;
  await nextTick();
  wantPreview.value = true;
}

// 非末段单档校验：min/max 非空且 min < max
function isLevelSegmentValid(cur: ScoringLevel): boolean {
  if (cur.minScore === null || cur.maxScore === null) return false;
  return cur.minScore < cur.maxScore;
}

// 相邻不重叠：前段 maxScore <= 后段 minScore
function isAdjacentNonOverlap(prev: ScoringLevel, cur: ScoringLevel): boolean {
  if (prev.maxScore === null || prev.maxScore === undefined) return true;
  if (cur.minScore === null) return false;
  return prev.maxScore <= cur.minScore;
}

// F3-SCORING-LEVELS-VALIDATE：保存前本地校验等级（后端仍最终权威）
function validateLevels(levels: ScoringLevel[]): boolean {
  if (levels.length < 2) return false;
  if (levels[0]?.minScore !== 0) return false;
  const last = levels[levels.length - 1]!;
  if (last.maxScore !== null && last.maxScore !== undefined) return false;
  for (let i = 0; i < levels.length; i++) {
    const cur = levels[i]!;
    if (i < levels.length - 1 && !isLevelSegmentValid(cur)) return false;
    if (i > 0 && !isAdjacentNonOverlap(levels[i - 1]!, cur)) return false;
  }
  return true;
}

// 乐观锁 409 退避（200/400/800ms）
const backoff = (attempt: number) =>
  new Promise((r) => setTimeout(r, [200, 400, 800][attempt]));

// S11-MASK：scoringRules 属 structVersion bump 字段，包 409 stale 重试
async function saveScoringRules() {
  const buildReq = () => ({
    id: questionnaireId.value,
    // lockVersion 必须回带(后端比 q.LockVersion != req.Data.GetLockVersion() → 409 stale)
    values: {
      scoringRules: JSON.stringify(rules),
      lockVersion: lockVersion.value,
    },
  });
  for (let attempt = 0; attempt < 3; attempt++) {
    try {
      await updateQuestionnaire(buildReq());
      notification.success({ message: $t('ui.notification.save_success') });
      return true;
    } catch (error: any) {
      // 乐观锁冲突：退避后重拉再重放；其余错误终止
      if (error?.status === 409 && attempt < 2) {
        await backoff(attempt);
        await loadRules();
        continue;
      }
      notification.error({ message: $t('ui.notification.save_failed') });
      return false;
    }
  }
  return false;
}

const [Drawer, drawerApi] = useVbenDrawer({
  onCancel() {
    drawerApi.close();
  },

  async onConfirm() {
    // LOCKED 只读直接关闭
    if (isLocked.value) {
      drawerApi.close();
      return;
    }
    setLoading(true);
    // 本地校验等级（不通过阻断，后端仍最终权威）
    if (!validateLevels(rules.levels)) {
      notification.error({ message: $t('page.que.scoring.warning') });
      setLoading(false);
      return;
    }
    const ok = await saveScoringRules();
    if (ok) drawerApi.close();
    setLoading(false);
  },

  onOpenChange(isOpen: boolean) {
    if (isOpen) {
      data.value = drawerApi.getData() ?? {};
      questionnaireId.value = Number(data.value.questionnaireId ?? 0);
      previewReq.id = questionnaireId.value;
      isLocked.value = !!data.value.locked;
      wantPreview.value = false;
      loadRules();
      setLoading(false);
    }
  },
});

function setLoading(v: boolean) {
  drawerApi.setState({ loading: v });
}
</script>

<template>
  <Drawer :title="getTitle" class="w-full max-w-[820px]">
    <a-spin :spinning="loading">
      <a-alert
        v-if="isLocked"
        class="mb-3"
        type="warning"
        show-icon
        :message="$t('page.que.scoring.lockedTip')"
      />

      <div class="mb-3 flex items-center">
        <span class="mr-3">{{ $t('page.que.scoring.enabled') }}</span>
        <a-switch
          :checked="rules.enabled"
          :disabled="isLocked"
          @change="handleEnabledChange"
        />
      </div>

      <div v-if="rules.enabled">
        <div class="mb-2 flex items-center justify-between">
          <span class="font-semibold">{{ $t('page.que.scoring.levels') }}</span>
          <a-button
            size="small"
            type="primary"
            :disabled="isLocked"
            @click="addLevel"
          >
            {{ $t('page.que.scoring.addLevel') }}
          </a-button>
        </div>

        <a-table
          row-key="code"
          size="small"
          :columns="levelColumns"
          :data-source="rules.levels"
          :pagination="false"
        >
          <template #bodyCell="{ column, record, index }">
            <template v-if="column.dataIndex === 'code'">
              <a-input
                v-model:value="record.code"
                size="small"
                :disabled="isLocked"
              />
            </template>
            <template v-else-if="column.dataIndex === 'name'">
              <a-input
                v-model:value="record.name"
                size="small"
                :disabled="isLocked"
              />
            </template>
            <template v-else-if="column.dataIndex === 'minScore'">
              <a-input-number
                v-model:value="record.minScore"
                size="small"
                :disabled="isLocked"
                class="w-full"
              />
            </template>
            <template v-else-if="column.dataIndex === 'maxScore'">
              <a-input-number
                v-model:value="record.maxScore"
                size="small"
                :disabled="isLocked"
                class="w-full"
              />
            </template>
            <template v-else-if="column.dataIndex === 'color'">
              <a-space>
                <input
                  type="color"
                  class="h-6 w-8 cursor-pointer border-0 bg-transparent p-0"
                  :value="record.color"
                  :disabled="isLocked"
                  @input="
                    (e) => (record.color = (e.target as HTMLInputElement).value)
                  "
                />
                <a-input
                  v-model:value="record.color"
                  size="small"
                  style="width: 90px"
                  :disabled="isLocked"
                />
              </a-space>
            </template>
            <template v-else-if="column.dataIndex === 'advice'">
              <a-input
                v-model:value="record.advice"
                size="small"
                :disabled="isLocked"
              />
            </template>
            <template v-else-if="column.dataIndex === 'action'">
              <a-button
                danger
                type="link"
                size="small"
                :icon="h(LucideTrash2)"
                :disabled="isLocked"
                @click="removeLevel(index)"
              />
            </template>
          </template>
        </a-table>

        <div class="mt-4">
          <a-button :loading="previewLoading" @click="handlePreview">
            {{ $t('page.que.scoring.preview') }}
          </a-button>
        </div>

        <a-card
          v-if="previewData"
          class="mt-3"
          size="small"
          :title="$t('page.que.scoring.previewTitle')"
        >
          <p>
            <span class="font-semibold">
              {{ $t('page.que.scoring.maxPossibleScore') }}：
            </span>
            {{ previewMax }}
          </p>
          <p>
            <span class="font-semibold">
              {{ $t('page.que.scoring.warning') }}：
            </span>
            {{ previewWarning || $t('page.que.scoring.noWarning') }}
          </p>
          <a-table
            v-if="previewLevels.length > 0"
            row-key="code"
            size="small"
            :pagination="false"
            :data-source="previewLevels"
            :columns="[
              {
                title: $t('page.que.scoring.colCode'),
                dataIndex: 'code',
              },
              {
                title: $t('page.que.scoring.colName'),
                dataIndex: 'name',
              },
              {
                title: $t('page.que.scoring.colMin'),
                dataIndex: 'minScore',
              },
              {
                title: $t('page.que.scoring.colMax'),
                dataIndex: 'maxScore',
              },
            ]"
          />
        </a-card>
      </div>
    </a-spin>
  </Drawer>
</template>
