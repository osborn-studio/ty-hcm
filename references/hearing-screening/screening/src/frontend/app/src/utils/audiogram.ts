// src/frontend/app/src/utils/audiogram.ts
// 听力图绘图策略（纯函数）——移植自管理端 _shared/charts/chart-data.ts，
// 两端策略必须保持一致：符号体系/分段规则/掩蔽行布局/频率网格。

export type AudiogramConduction = 'air' | 'bone' | 'soundfield' | 'unknown'
export type AudiogramSide = 'left' | 'right' | 'unknown'
export type AudiogramResponseStatus = 'no_response' | 'normal'

export interface AudiogramPoint {
  freqHz: number
  thresholdDb: number
  maskingDb?: number
  maskingFreqHz?: number
  responseStatus?: string
}

export interface AudiogramCurve {
  side: string
  conduction: string
  points: AudiogramPoint[]
}

/** 标准频率网格（与管理端一致）；数据中的非标准频率按序并入 */
export const STANDARD_AUDIOGRAM_FREQUENCIES = [
  125, 250, 500, 750, 1000, 1500, 2000, 3000, 4000, 6000, 8000,
]

/** 状态归一化：空串/未知一律按正常应答 */
export function normalizeStatus(p: AudiogramPoint): AudiogramResponseStatus {
  const s = (p.responseStatus || '').toLowerCase()
  if (
    s === 'no_response' ||
    s === 'audiogram_response_status_no_response' ||
    s.endsWith('noresponse')
  ) {
    return 'no_response'
  }
  return 'normal'
}

/** 标准频率与有效数据频率的有序并集 */
export function audiogramFrequencies(curves: AudiogramCurve[]): number[] {
  const set = new Set(STANDARD_AUDIOGRAM_FREQUENCIES)
  for (const curve of curves || []) {
    for (const p of curve.points || []) {
      if (Number.isFinite(p.freqHz) && p.freqHz > 0) set.add(p.freqHz)
    }
  }
  return [...set].sort((a, b) => a - b)
}

/** 双耳分面板：右耳在前；未知侧别不进面板 */
export function splitAudiogramPanels(curves: AudiogramCurve[]) {
  return {
    right: (curves || []).filter((c) => c.side === 'right'),
    left: (curves || []).filter((c) => c.side === 'left'),
  }
}

/** 无应答点会中断普通阈值折线（分段连线规则） */
export function audiogramSegments(
  points: AudiogramPoint[],
): Array<{ from: AudiogramPoint; to: AudiogramPoint }> {
  const sorted = [...(points || [])].sort((a, b) => a.freqHz - b.freqHz)
  const segments: Array<{ from: AudiogramPoint; to: AudiogramPoint }> = []
  let prev: AudiogramPoint | undefined
  for (const p of sorted) {
    if (normalizeStatus(p) === 'no_response') {
      prev = undefined
      continue
    }
    if (prev) segments.push({ from: prev, to: p })
    prev = p
  }
  return segments
}

export interface AudiogramMaskRow {
  conduction: 'air' | 'bone'
  points: Array<{ freqHz: number; maskingDb: number }>
}

/** 掩蔽区固定气导、骨导两行；按字段存在性保留 0 dB */
export function audiogramMaskRows(curves: AudiogramCurve[]): AudiogramMaskRow[] {
  return (['air', 'bone'] as const)
    .map((conduction) => ({
      conduction,
      points: (curves || [])
        .filter((c) => c.conduction === conduction)
        .flatMap((c) =>
          (c.points || [])
            .filter((p) => p.maskingDb !== undefined)
            .map((p) => ({
              freqHz: p.maskingFreqHz ?? p.freqHz,
              maskingDb: p.maskingDb as number,
            })),
        )
        .sort((a, b) => a.freqHz - b.freqHz),
    }))
    .filter((row) => row.points.length > 0)
}
