/**
 * 设备 XML 解析结果的图表数据整形（纯函数，可单测）
 * 计划 203834 任务 0006：检测报告「解析结果」页由纯表格改为图表 + 明细表格并存。
 *
 * 契约来源：device_file_action.parsedJson.typed（契约 §3.3）。
 * 关键约束：typed 内所有数值字段**可能为 null**，整形时必须逐点过滤，
 * 否则 ECharts 会断线或直接抛错。
 */

// —— 入参类型（与 action-result.vue 的 typed 结构对齐，字段均可空）——

export interface ToneThrPointInput {
  freqHz?: null | number;
  maskingDb?: null | number;
  maskingDbHl?: null | number;
  maskingFreqHz?: null | number;
  rawStatus?: null | string;
  responseStatus?: null | string;
  thresholdDb?: null | number;
  thresholdDbHl?: null | number;
}

export interface ToneThrCurveInput {
  conduction?: null | string;
  maskingOutput?: null | string;
  maskingTransducer?: null | string;
  output?: null | string;
  points?: null | ToneThrPointInput[];
  side?: null | string;
  transducer?: null | string;
}

export interface TympanogramInput {
  ecvMl?: null | number;
  staticAdmittanceMmho?: null | number;
  tppDaPa?: null | number;
  tympType?: null | string;
}

export interface DpGramPointInput {
  dp1LevelDb?: null | number;
  dp1NoiseDb?: null | number;
  f2Hz?: null | number;
  pointResult?: null | string;
}

export interface DpGramInput {
  points?: DpGramPointInput[] | null;
  result?: null | string;
}

export interface TeOaeBandInput {
  accepted?: boolean | null;
  emissionStrengthDb?: null | number;
  frequencyHz?: null | number;
  snRatioDb?: null | number;
}

export interface TeOaeCurveInput {
  bands?: null | TeOaeBandInput[];
}

// —— 听力图（复用共享 AudiogramChart 组件的入参形状）——

export type AudiogramConduction = 'air' | 'bone' | 'soundfield' | 'unknown';
export type AudiogramResponseStatus = 'no_response' | 'normal';
export type AudiogramSide = 'left' | 'right' | 'unknown';
export type AudiogramSymbol =
  | 'left-air'
  | 'left-air-masked'
  | 'left-bone'
  | 'left-bone-masked'
  | 'right-air'
  | 'right-air-masked'
  | 'right-bone'
  | 'right-bone-masked';

export interface AudiogramPoint {
  freqHz: number;
  maskingDb?: number;
  maskingFreqHz?: number;
  rawStatus?: string;
  responseStatus: AudiogramResponseStatus;
  thresholdDb: number;
}

export interface AudiogramCurve {
  conduction: AudiogramConduction;
  maskingOutput?: string;
  maskingTransducer?: string;
  output?: string;
  points: AudiogramPoint[];
  side: AudiogramSide;
  transducer?: string;
}

export interface AudiogramLineSegment {
  from: AudiogramPoint;
  to: AudiogramPoint;
}

export interface AudiogramMaskRow {
  conduction: 'air' | 'bone';
  points: Array<{ freqHz: number; maskingDb: number }>;
}

export const STANDARD_AUDIOGRAM_FREQUENCIES = [
  125, 250, 500, 750, 1000, 1500, 2000, 3000, 4000, 6000, 8000,
];

// 数值有效性判定：null/undefined/NaN 一律视为无效点
function isNum(value?: null | number): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

/**
 * typed toneThr 或生成式 API AudiogramCurve → 共享 AudiogramChart 入参。
 * 历史数据缺掩蔽/状态时补为无掩蔽、正常应答；未知侧别/传导保留给数值表，
 * 不伪装成左耳气导进入双耳面板。
 */
export function toAudiogramCurves(
  curves: ToneThrCurveInput[],
): AudiogramCurve[] {
  const out: AudiogramCurve[] = [];
  for (const curve of curves ?? []) {
    const points = (curve.points ?? [])
      .map((point) => normalizeAudiogramPoint(point))
      .filter((point): point is AudiogramPoint => point !== null)
      .sort((a, b) => a.freqHz - b.freqHz);
    // 无有效点的曲线不进图
    if (points.length === 0) continue;
    out.push({
      side: normalizeAudiogramSide(curve.side),
      conduction: normalizeAudiogramConduction(curve.conduction),
      output: nonEmptyString(curve.output),
      transducer: nonEmptyString(curve.transducer),
      maskingOutput: nonEmptyString(curve.maskingOutput),
      maskingTransducer: nonEmptyString(curve.maskingTransducer),
      points,
    });
  }
  return out;
}

function normalizeAudiogramPoint(
  point: ToneThrPointInput,
): AudiogramPoint | null {
  const threshold = isNum(point.thresholdDbHl)
    ? point.thresholdDbHl
    : point.thresholdDb;
  if (!isNum(point.freqHz) || point.freqHz <= 0 || !isNum(threshold)) {
    return null;
  }
  const normalized: AudiogramPoint = {
    freqHz: point.freqHz,
    thresholdDb: threshold,
    responseStatus: normalizeAudiogramResponseStatus(
      point.responseStatus,
      point.rawStatus,
    ),
  };
  const maskingDb = isNum(point.maskingDbHl)
    ? point.maskingDbHl
    : point.maskingDb;
  if (isNum(maskingDb)) {
    normalized.maskingDb = maskingDb;
    if (isNum(point.maskingFreqHz) && point.maskingFreqHz > 0) {
      normalized.maskingFreqHz = point.maskingFreqHz;
    }
  }
  const rawStatus = nonEmptyString(point.rawStatus);
  if (rawStatus) normalized.rawStatus = rawStatus;
  return normalized;
}

function normalizeAudiogramSide(side?: null | string): AudiogramSide {
  if (side === 'left' || side === 'right') return side;
  return 'unknown';
}

function normalizeAudiogramConduction(
  conduction?: null | string,
): AudiogramConduction {
  if (
    conduction === 'air' ||
    conduction === 'bone' ||
    conduction === 'soundfield'
  ) {
    return conduction;
  }
  return 'unknown';
}

function normalizeAudiogramResponseStatus(
  status?: null | string,
  rawStatus?: null | string,
): AudiogramResponseStatus {
  const normalizedStatus = status?.toLowerCase();
  const normalizedRaw = rawStatus?.toLowerCase();
  if (
    normalizedStatus === 'no_response' ||
    normalizedStatus === 'audiogram_response_status_no_response' ||
    normalizedStatus?.endsWith('noresponse') ||
    normalizedRaw?.endsWith('noresponse')
  ) {
    return 'no_response';
  }
  return 'normal';
}

function nonEmptyString(value?: null | string): string | undefined {
  const normalized = value?.trim();
  return normalized || undefined;
}

// 标准频率与数据中有效非标准频率的有序并集。
export function audiogramFrequencies(curves: AudiogramCurve[]): number[] {
  const frequencies = new Set(STANDARD_AUDIOGRAM_FREQUENCIES);
  for (const curve of curves ?? []) {
    for (const point of curve.points ?? []) {
      if (Number.isFinite(point.freqHz) && point.freqHz > 0) {
        frequencies.add(point.freqHz);
      }
    }
  }
  return [...frequencies].sort((a, b) => a - b);
}

// 固定右耳在前、左耳在后；未知侧别不进入双耳面板。
export function splitAudiogramPanels(curves: AudiogramCurve[]) {
  return {
    right: (curves ?? []).filter((curve) => curve.side === 'right'),
    left: (curves ?? []).filter((curve) => curve.side === 'left'),
    unknown: (curves ?? []).filter(
      (curve) => curve.side !== 'left' && curve.side !== 'right',
    ),
  };
}

// 八类听力图符号映射。
export function audiogramSymbol(
  side: 'left' | 'right',
  conduction: 'air' | 'bone',
  masked: boolean,
): AudiogramSymbol {
  return `${side}-${conduction}${masked ? '-masked' : ''}` as AudiogramSymbol;
}

// 无应答点会中断普通阈值折线。
export function audiogramSegments(
  points: AudiogramPoint[],
): AudiogramLineSegment[] {
  const sorted = [...(points ?? [])].sort((a, b) => a.freqHz - b.freqHz);
  const segments: AudiogramLineSegment[] = [];
  let previous: AudiogramPoint | undefined;
  for (const point of sorted) {
    if (point.responseStatus === 'no_response') {
      previous = undefined;
      continue;
    }
    if (previous) segments.push({ from: previous, to: point });
    previous = point;
  }
  return segments;
}

// 掩蔽区固定气导、骨导两行；使用字段存在性保留 0 dB。
export function audiogramMaskRows(
  curves: AudiogramCurve[],
): AudiogramMaskRow[] {
  return (['air', 'bone'] as const)
    .map((conduction) => ({
      conduction,
      points: (curves ?? [])
        .filter((curve) => curve.conduction === conduction)
        .flatMap((curve) =>
          curve.points
            .filter((point) => point.maskingDb !== undefined)
            .map((point) => ({
              freqHz: point.maskingFreqHz ?? point.freqHz,
              maskingDb: point.maskingDb as number,
            })),
        )
        .sort((a, b) => a.freqHz - b.freqHz),
    }))
    .filter((row) => row.points.length > 0);
}

// —— 鼓室图 ——

export interface TympanogramPoint {
  admittanceMmho: number;
  ecvMl?: null | number;
  pressureDaPa: number;
  tympType: string;
}

/**
 * 鼓室图数据整形。
 * ⚠️ typed.tympanograms 只有**峰值参数**（tpp/静态导纳等），没有压力-导纳采样序列，
 * 因此不能画传统的鼓室曲线，只能把峰值点画在「压力-导纳」平面上，
 * 配合正常范围参考框判读分型（A/As/Ad/B/C）。缺 tpp 或静态导纳的记录无法定位，丢弃。
 */
export function toTympanogramPoints(
  items: TympanogramInput[],
): TympanogramPoint[] {
  return (items ?? [])
    .filter((it) => isNum(it.tppDaPa) && isNum(it.staticAdmittanceMmho))
    .map((it) => ({
      pressureDaPa: it.tppDaPa as number,
      admittanceMmho: it.staticAdmittanceMmho as number,
      tympType: it.tympType ?? '—',
      ecvMl: it.ecvMl,
    }));
}

// —— DP-gram ——

export interface DpGramSeries {
  // 通过/未通过标记（点色区分；无 pointResult 时为空串）
  noise: { f2Hz: number; value: number }[];
  response: { f2Hz: number; result: string; value: number }[];
}

/**
 * DP-gram 数据整形：响应幅值与噪声底分两条序列，按 f2 频率升序。
 * f2Hz 缺失的点无法定位横轴，丢弃；幅值/噪声各自独立过滤（只有噪声的点仍可画噪声底）。
 */
export function toDpGramSeries(grams: DpGramInput[]): DpGramSeries {
  const response: DpGramSeries['response'] = [];
  const noise: DpGramSeries['noise'] = [];
  for (const gram of grams ?? []) {
    for (const p of gram.points ?? []) {
      // 无 f2 频率则无法定位横轴
      if (!isNum(p.f2Hz)) continue;
      if (isNum(p.dp1LevelDb)) {
        response.push({
          f2Hz: p.f2Hz,
          value: p.dp1LevelDb,
          result: p.pointResult ?? '',
        });
      }
      if (isNum(p.dp1NoiseDb)) {
        noise.push({ f2Hz: p.f2Hz, value: p.dp1NoiseDb });
      }
    }
  }
  // 按频率升序，避免设备原文乱序导致折线回折
  response.sort((a, b) => a.f2Hz - b.f2Hz);
  noise.sort((a, b) => a.f2Hz - b.f2Hz);
  return { response, noise };
}

// —— TEOAE ——

export interface TeOaeBand {
  accepted: boolean;
  emissionStrengthDb: number;
  frequencyHz: number;
  snRatioDb: null | number;
}

/**
 * TEOAE 频带数据整形：按频率升序；缺频率或缺发射强度的频带无法成柱，丢弃。
 * accepted 缺省按 false（未通过）处理——保守取向，不把未知判为通过。
 */
export function toTeOaeBands(curves: TeOaeCurveInput[]): TeOaeBand[] {
  const out: TeOaeBand[] = [];
  for (const curve of curves ?? []) {
    for (const b of curve.bands ?? []) {
      // 频率与发射强度是成柱的必要条件
      if (!isNum(b.frequencyHz) || !isNum(b.emissionStrengthDb)) continue;
      out.push({
        frequencyHz: b.frequencyHz,
        emissionStrengthDb: b.emissionStrengthDb,
        snRatioDb: isNum(b.snRatioDb) ? b.snRatioDb : null,
        accepted: b.accepted === true,
      });
    }
  }
  out.sort((a, b) => a.frequencyHz - b.frequencyHz);
  return out;
}
