<script lang="ts" setup>
import { computed } from 'vue';

import { JsonViewer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { type screeningservicev1_DeviceFileAction as DeviceFileAction } from '#/api';
// 图表组件与数据整形（计划 203834 任务 0006；听力图与医生端结果页共用同一组件）
import AudiogramChart from '#/views/app/_shared/charts/AudiogramChart.vue';
import {
  toAudiogramCurves,
  toDpGramSeries,
  toTeOaeBands,
  toTympanogramPoints,
} from '#/views/app/_shared/charts/chart-data';
import DpGramChart from '#/views/app/_shared/charts/DpGramChart.vue';
import TeOaeChart from '#/views/app/_shared/charts/TeOaeChart.vue';
import TympanogramChart from '#/views/app/_shared/charts/TympanogramChart.vue';

// 强类型结构（契约 §3.3 parsedJson.typed，数值字段可能为 null，渲染需空值容错）
interface ToneThrPoint {
  freqHz?: null | number;
  maskingDb?: null | number;
  maskingFreqHz?: null | number;
  rawStatus?: null | string;
  responseStatus?: null | string;
  thresholdDb?: null | number;
}
interface ToneThrCurve {
  conduction?: null | string;
  maskingOutput?: null | string;
  maskingTransducer?: null | string;
  output?: null | string;
  points?: null | ToneThrPoint[];
  side?: null | string;
  transducer?: null | string;
}
interface Tympanogram {
  tympType?: null | string;
  twDaPa?: null | number;
  staticAdmittanceMmho?: null | number;
  tppDaPa?: null | number;
  ecvMl?: null | number;
  probeToneFrequencyHz?: null | number;
  pressureDaPa?: null | number;
  device?: null | string;
  serialNo?: null | string;
}
interface DpGramPoint {
  f1Hz?: null | number;
  f2Hz?: null | number;
  dp1LevelDb?: null | number;
  dp1NoiseDb?: null | number;
  pointResult?: null | string;
}
interface DpGram {
  result?: null | string;
  timestamp?: null | string;
  points?: DpGramPoint[] | null;
}
interface TeOaeBand {
  frequencyHz?: null | number;
  emissionStrengthDb?: null | number;
  snRatioDb?: null | number;
  accepted?: boolean | null;
}
interface TeOaeCurve {
  accepted?: null | number;
  rejected?: null | number;
  bands?: null | TeOaeBand[];
}
interface ParsedResult {
  generic?: unknown;
  typed?: {
    dpGrams?: DpGram[] | null;
    etfpTestCount?: null | number;
    reflexTestCount?: null | number;
    teOaeCurves?: null | TeOaeCurve[];
    toneThr?: null | ToneThrCurve[];
    tympanograms?: null | Tympanogram[];
  } | null;
}

const props = defineProps<{ action: DeviceFileAction }>();

// parsedJson 是 JSON 字符串，反序列化失败时按原文兜底展示
const parsed = computed<null | ParsedResult>(() => {
  if (!props.action.parsedJson) {
    return null;
  }
  try {
    return JSON.parse(props.action.parsedJson) as ParsedResult;
  } catch {
    return null;
  }
});

const category = computed(() => props.action.category ?? 'unknown');

const CATEGORY_COLOR_MAP: Record<string, string> = {
  audiogram: '#1677FF',
  impedance: '#13C2C2',
  oae: '#722ED1',
  rem: '#FA8C16',
  hit: '#EB2F96',
  video_otoscopy: '#52C41A',
  speech_mapping: '#2F54EB',
  other_info: '#8C8C8C',
  unknown: '#C9CDD4',
};

const categoryColor = computed(
  () => CATEGORY_COLOR_MAP[category.value] ?? '#C9CDD4',
);

function categoryToName(value: string) {
  return CATEGORY_COLOR_MAP[value]
    ? $t(`enum.deviceFile.category.${value}`)
    : value;
}

// 数值/文本空值容错展示
function display(value?: boolean | null | number | string): string {
  if (value === null || value === undefined || value === '') {
    return '-';
  }
  return String(value);
}

function sideToName(side?: null | string) {
  return side === 'left' || side === 'right'
    ? $t(`enum.deviceFile.side.${side}`)
    : display(side);
}

function conductionToName(conduction?: null | string) {
  return conduction === 'air' ||
    conduction === 'bone' ||
    conduction === 'soundfield'
    ? $t(`enum.deviceFile.conduction.${conduction}`)
    : display(conduction);
}

function responseStatusToName(point: ToneThrPoint) {
  const noResponse =
    point.responseStatus?.toLowerCase() === 'no_response' ||
    point.rawStatus?.toLowerCase().endsWith('noresponse');
  return noResponse
    ? $t('page.deviceFile.audiogram.noResponse')
    : $t('page.deviceFile.audiogram.normalResponse');
}

// 分类命中强类型数据时走强类型表格，否则回落 generic JSON 树
const toneThrCurves = computed<ToneThrCurve[]>(() =>
  category.value === 'audiogram' && Array.isArray(parsed.value?.typed?.toneThr)
    ? (parsed.value?.typed?.toneThr ?? [])
    : [],
);

const tympanograms = computed<Tympanogram[]>(() =>
  category.value === 'impedance' &&
  Array.isArray(parsed.value?.typed?.tympanograms)
    ? (parsed.value?.typed?.tympanograms ?? [])
    : [],
);

const dpGrams = computed<DpGram[]>(() =>
  category.value === 'oae' && Array.isArray(parsed.value?.typed?.dpGrams)
    ? (parsed.value?.typed?.dpGrams ?? [])
    : [],
);

const teOaeCurves = computed<TeOaeCurve[]>(() =>
  category.value === 'oae' && Array.isArray(parsed.value?.typed?.teOaeCurves)
    ? (parsed.value?.typed?.teOaeCurves ?? [])
    : [],
);

const hasTyped = computed(
  () =>
    toneThrCurves.value.length > 0 ||
    tympanograms.value.length > 0 ||
    dpGrams.value.length > 0 ||
    teOaeCurves.value.length > 0,
);

// —— 图表数据（纯函数整形，逐点过滤空值；整形后为空即不渲染图，回落明细表格）——

// 双耳面板允许单点/仅骨导；未知侧别和声场仍只在下方明细表展示。
const audiogramCurves = computed(() => toAudiogramCurves(toneThrCurves.value));
const canDrawAudiogram = computed(() =>
  audiogramCurves.value.some(
    (curve) =>
      (curve.side === 'left' || curve.side === 'right') &&
      (curve.conduction === 'air' || curve.conduction === 'bone') &&
      curve.points.length > 0,
  ),
);

// 鼓室图峰值点（压力-导纳平面散点）
const tympanogramPoints = computed(() =>
  toTympanogramPoints(tympanograms.value),
);

// DP-gram 响应/噪声两序列
const dpGramSeries = computed(() => toDpGramSeries(dpGrams.value));
const canDrawDpGram = computed(
  () =>
    dpGramSeries.value.response.length > 0 ||
    dpGramSeries.value.noise.length > 0,
);

// TEOAE 频带
const teOaeBands = computed(() => toTeOaeBands(teOaeCurves.value));

// 鼓室图参数行（仅展示有值的参数列）
const TYMP_FIELDS = [
  'tympType',
  'twDaPa',
  'staticAdmittanceMmho',
  'tppDaPa',
  'ecvMl',
  'probeToneFrequencyHz',
  'pressureDaPa',
  'device',
  'serialNo',
] as const;

const tympColumns = computed(() =>
  TYMP_FIELDS.filter((field) =>
    tympanograms.value.some(
      (item) => item[field] !== null && item[field] !== undefined,
    ),
  ).map((field) => ({
    title: $t(`page.deviceFile.impedance.${field}`),
    dataIndex: field,
    key: field,
    customRender: ({ value }: { value: unknown }) =>
      display(value as null | number | string),
  })),
);

const dpGramColumns = [
  { title: $t('page.deviceFile.oae.f1Hz'), dataIndex: 'f1Hz', key: 'f1Hz' },
  { title: $t('page.deviceFile.oae.f2Hz'), dataIndex: 'f2Hz', key: 'f2Hz' },
  {
    title: $t('page.deviceFile.oae.dp1LevelDb'),
    dataIndex: 'dp1LevelDb',
    key: 'dp1LevelDb',
  },
  {
    title: $t('page.deviceFile.oae.dp1NoiseDb'),
    dataIndex: 'dp1NoiseDb',
    key: 'dp1NoiseDb',
  },
  {
    title: $t('page.deviceFile.oae.pointResult'),
    dataIndex: 'pointResult',
    key: 'pointResult',
  },
].map((column) => ({
  ...column,
  customRender: ({ value }: { value: unknown }) =>
    display(value as null | number | string),
}));

const teOaeColumns = [
  {
    title: $t('page.deviceFile.oae.frequencyHz'),
    dataIndex: 'frequencyHz',
    key: 'frequencyHz',
  },
  {
    title: $t('page.deviceFile.oae.emissionStrengthDb'),
    dataIndex: 'emissionStrengthDb',
    key: 'emissionStrengthDb',
  },
  {
    title: $t('page.deviceFile.oae.snRatioDb'),
    dataIndex: 'snRatioDb',
    key: 'snRatioDb',
  },
  {
    title: $t('page.deviceFile.oae.accepted'),
    dataIndex: 'accepted',
    key: 'accepted',
  },
].map((column) => ({
  ...column,
  customRender: ({ value }: { value: unknown }) =>
    display(value as boolean | null | number | string),
}));
</script>

<template>
  <a-card size="small" class="mb-3">
    <template #title>
      <a-space>
        <a-tag :color="categoryColor">{{ categoryToName(category) }}</a-tag>
        <span class="text-sm">{{ action.dataType }}</span>
      </a-space>
    </template>
    <template #extra>
      <!-- actionTime 为设备原文透传，宽容展示（契约 §3.3） -->
      <span class="text-muted-foreground text-xs">
        {{ display(action.actionTime) }}
      </span>
    </template>

    <div v-if="action.description" class="text-muted-foreground mb-2 text-xs">
      {{ action.description }}
    </div>

    <!-- 反序列化失败兜底：原文展示 -->
    <template v-if="!parsed">
      <a-alert
        :message="$t('page.deviceFile.action.parseJsonFailed')"
        type="warning"
        show-icon
        class="mb-2"
      />
      <!-- pre 空白敏感：prettier 与 vue/html-closing-bracket-newline 对该块要求互斥，
           以 prettier 产出为准并局部关闭该规则（既有写法，非本次引入） -->
      <!-- eslint-disable vue/html-closing-bracket-newline -->
      <pre
        class="max-h-60 overflow-auto whitespace-pre-wrap break-all text-xs"
        >{{ action.parsedJson }}</pre
      >
      <!-- eslint-enable vue/html-closing-bracket-newline -->
    </template>

    <!-- 视频耳镜：parsedJson 内嵌 Base64 图片巨大，默认折叠整卡内容 -->
    <a-collapse v-else-if="category === 'video_otoscopy'" ghost>
      <a-collapse-panel
        key="generic"
        :header="$t('page.deviceFile.action.genericView')"
      >
        <JsonViewer :value="parsed.generic" :expand-depth="1" boxed />
      </a-collapse-panel>
    </a-collapse>

    <template v-else>
      <!-- audiogram：听力图 + 曲线明细表 -->
      <template v-if="toneThrCurves.length > 0">
        <!-- 图在上：点数不足以成线时不出图，直接看下方明细 -->
        <AudiogramChart
          v-if="canDrawAudiogram"
          :curves="audiogramCurves"
          class="mb-2"
        />
        <div
          v-for="(curve, index) in toneThrCurves"
          :key="index"
          class="mb-3 last:mb-0"
        >
          <a-space class="mb-1" wrap>
            <a-tag :color="curve.side === 'right' ? 'red' : 'blue'">
              {{ sideToName(curve.side) }}
            </a-tag>
            <a-tag>{{ conductionToName(curve.conduction) }}</a-tag>
            <span v-if="curve.transducer" class="text-muted-foreground text-xs">
              {{ $t('page.deviceFile.audiogram.transducer') }}:
              {{ curve.transducer }}
            </span>
            <span v-if="curve.output" class="text-muted-foreground text-xs">
              {{ $t('page.deviceFile.audiogram.output') }}: {{ curve.output }}
            </span>
            <span
              v-if="curve.maskingOutput"
              class="text-muted-foreground text-xs"
            >
              {{ $t('page.deviceFile.audiogram.maskingOutput') }}:
              {{ curve.maskingOutput }}
            </span>
            <span
              v-if="curve.maskingTransducer"
              class="text-muted-foreground text-xs"
            >
              {{ $t('page.deviceFile.audiogram.maskingTransducer') }}:
              {{ curve.maskingTransducer }}
            </span>
          </a-space>
          <a-table
            size="small"
            :pagination="false"
            :columns="[
              {
                title: $t('page.deviceFile.audiogram.freqHz'),
                dataIndex: 'freqHz',
                key: 'freqHz',
              },
              {
                title: $t('page.deviceFile.audiogram.thresholdDb'),
                dataIndex: 'thresholdDb',
                key: 'thresholdDb',
              },
              {
                title: $t('page.deviceFile.audiogram.maskingFreqHz'),
                dataIndex: 'maskingFreqHz',
                key: 'maskingFreqHz',
              },
              {
                title: $t('page.deviceFile.audiogram.maskingDb'),
                dataIndex: 'maskingDb',
                key: 'maskingDb',
              },
              {
                title: $t('page.deviceFile.audiogram.responseStatus'),
                dataIndex: 'responseStatus',
                key: 'responseStatus',
              },
            ]"
            :data-source="
              (curve.points ?? []).map((p, i) => ({
                key: i,
                freqHz: display(p.freqHz),
                thresholdDb: display(p.thresholdDb),
                maskingFreqHz: display(p.maskingFreqHz),
                maskingDb: display(p.maskingDb),
                responseStatus: responseStatusToName(p),
              }))
            "
          />
        </div>
      </template>

      <!-- impedance：鼓室图（压力-导纳峰值散点 + 正常范围参考框）+ 参数表 -->
      <template v-else-if="tympanograms.length > 0">
        <!-- 缺峰压或静态声导纳的记录无法定位，整形后为空即不出图 -->
        <TympanogramChart
          v-if="tympanogramPoints.length > 0"
          :points="tympanogramPoints"
          class="mb-2"
        />
        <a-table
          size="small"
          :pagination="false"
          :columns="tympColumns"
          :data-source="tympanograms.map((item, i) => ({ key: i, ...item }))"
        />
        <div
          v-if="
            parsed.typed?.reflexTestCount !== null &&
            parsed.typed?.reflexTestCount !== undefined
          "
          class="text-muted-foreground mt-2 text-xs"
        >
          {{ $t('page.deviceFile.impedance.reflexTestCount') }}:
          {{ parsed.typed?.reflexTestCount }} ｜
          {{ $t('page.deviceFile.impedance.etfpTestCount') }}:
          {{ display(parsed.typed?.etfpTestCount) }}
        </div>
      </template>

      <!-- oae：DP-gram 折线（响应 vs 噪声底）+ TEOAE 频带柱状，均随明细表并存 -->
      <template v-else-if="dpGrams.length > 0 || teOaeCurves.length > 0">
        <DpGramChart v-if="canDrawDpGram" :series="dpGramSeries" class="mb-2" />
        <TeOaeChart
          v-if="teOaeBands.length > 0"
          :bands="teOaeBands"
          class="mb-2"
        />
        <div
          v-for="(gram, index) in dpGrams"
          :key="`dp-${index}`"
          class="mb-3 last:mb-0"
        >
          <a-space class="mb-1" wrap>
            <a-tag color="purple">{{ $t('page.deviceFile.oae.dpGram') }}</a-tag>
            <span class="text-muted-foreground text-xs">
              {{ $t('page.deviceFile.oae.result') }}:
              {{ display(gram.result) }} ｜
              {{ $t('page.deviceFile.oae.timestamp') }}:
              {{ display(gram.timestamp) }}
            </span>
          </a-space>
          <a-table
            size="small"
            :pagination="false"
            :columns="dpGramColumns"
            :data-source="(gram.points ?? []).map((p, i) => ({ key: i, ...p }))"
          />
        </div>
        <div
          v-for="(curve, index) in teOaeCurves"
          :key="`te-${index}`"
          class="mb-3 last:mb-0"
        >
          <a-space class="mb-1" wrap>
            <a-tag color="purple">{{ $t('page.deviceFile.oae.teOae') }}</a-tag>
            <span class="text-muted-foreground text-xs">
              {{ $t('page.deviceFile.oae.accepted') }}:
              {{ display(curve.accepted) }} ｜
              {{ $t('page.deviceFile.oae.rejected') }}:
              {{ display(curve.rejected) }}
            </span>
          </a-space>
          <a-table
            size="small"
            :pagination="false"
            :columns="teOaeColumns"
            :data-source="(curve.bands ?? []).map((b, i) => ({ key: i, ...b }))"
          />
        </div>
      </template>

      <!-- 其余类别与无 typed 兜底：generic JSON 树（默认收起深层） -->
      <JsonViewer v-else :value="parsed.generic" :expand-depth="2" boxed />

      <!-- 命中强类型时同时提供原始结构折叠入口 -->
      <a-collapse v-if="hasTyped" ghost class="mt-2">
        <a-collapse-panel
          key="generic"
          :header="$t('page.deviceFile.action.genericView')"
        >
          <JsonViewer :value="parsed.generic" :expand-depth="1" boxed />
        </a-collapse-panel>
      </a-collapse>
    </template>
  </a-card>
</template>
