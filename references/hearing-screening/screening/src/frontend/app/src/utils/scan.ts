// src/frontend/app/src/utils/scan.ts
// MINI-HOME R2 模块：扫码结果解析工具
// 区分活动码和门店码

/**
 * 扫码结果类型
 */
export enum ScanResultType {
  /** 活动码：ACT-xxxxxxxx-xx 或 JSON {"code":"ACT-xxx","vc":"xxx"} */
  ACTIVITY = 'ACTIVITY',
  /** 门店码：JSON {"t":"S","s":42} 或旧格式 pages/store/index?... */
  STORE = 'STORE',
  /** 未知格式 */
  UNKNOWN = 'UNKNOWN',
}

/**
 * 扫码结果
 */
export interface ScanResult {
  /** 结果类型 */
  type: ScanResultType
  /** 活动码（type=ACTIVITY 时有值） */
  activityCode?: string
  /** 门店ID（type=STORE 时有值） */
  storeId?: number
  /** 优惠券标识（type=ACTIVITY 且活动码 JSON 带 vc 字段时有值，供后续发券配置定位） */
  vc?: string
  /** 原始扫码内容 */
  raw: string
}

/**
 * 解析扫码结果
 */
export function parseScanResult(content: string): ScanResult {
  const trimmed = content.trim()

  // 1. 活动码直接格式：ACT-xxxxxxxx-xx
  if (/^ACT-\d{8}-\d{2,3}$/.test(trimmed)) {
    return {
      type: ScanResultType.ACTIVITY,
      activityCode: trimmed,
      raw: content,
    }
  }

  // 2. JSON 格式：活动码 {"code":"ACT-xxx","vc":"xxx"} 或门店码 {"t":"S","s":42}
  if (trimmed.startsWith('{')) {
    try {
      const json = JSON.parse(trimmed)
      // 活动码 JSON（vc 为可选优惠券标识，透传供后续发券配置定位，不在此处消费）
      if (json.code && /^ACT-\d{8}-\d{2,3}$/.test(json.code)) {
        return {
          type: ScanResultType.ACTIVITY,
          activityCode: json.code,
          vc: typeof json.vc === 'string' ? json.vc : undefined,
          raw: content,
        }
      }
      // 门店码 JSON：{"t":"S","s":42,"v":"verifyCode"}
      if (json.t === 'S' && typeof json.s === 'number') {
        return {
          type: ScanResultType.STORE,
          storeId: json.s,
          raw: content,
        }
      }
    } catch {
      // 非 JSON，继续
    }
  }

  // 3. 门店码旧格式：小程序路径 pages/store/index?...（向后兼容旧版生成的二维码）
  if (trimmed.startsWith('pages/store/index')) {
    try {
      const queryMatch = trimmed.match(/\?(.+)$/)
      if (queryMatch) {
        const params = new URLSearchParams(queryMatch[1])
        const storeId = params.get('id')
        if (storeId) {
          return {
            type: ScanResultType.STORE,
            storeId: parseInt(storeId, 10),
            raw: content,
          }
        }
      }
    } catch {
      // 解析失败，继续
    }
  }

  // 4. 未知格式
  return {
    type: ScanResultType.UNKNOWN,
    raw: content,
  }
}

/**
 * 判断是否为活动码
 */
export function isActivityCode(code: string): boolean {
  return /^ACT-\d{8}-\d{2,3}$/.test(code)
}

/**
 * 从 App onLaunch/onShow 启动参数中提取扫码入场活动码（PRD §4.1）
 * 来源优先级：options.query.code（普通带参二维码）> options.query.scene（小程序码 scene 参数，需 decode）
 * 注意：options.scene 是数字场景值（1011 扫码等），不是 scene 参数——
 * 旧实现误读 options.scene 导致小程序码入口从未解析成功（942720 订正）
 * 命中活动码正则才返回，否则空串；纯函数供 onLaunch（冷启动）与 onShow（热启动重新扫码）复用
 */
export function extractLaunchActivityCode(options: any): string {
  const raw = options?.query?.code || options?.query?.scene
  const code = raw ? decodeURIComponent(String(raw)) : ''
  return isActivityCode(code) ? code : ''
}

// 扫码族场景值：1011 扫二维码 / 1012 长按图片识码 / 1013 相册选图识码 /
// 1047 扫小程序码 / 1048 长按识别小程序码 / 1049 相册选图识别小程序码
const SCAN_ENTRY_SCENES = new Set([1011, 1012, 1013, 1047, 1048, 1049])

/**
 * 是否扫码族入口场景（入参为启动 options.scene 数字场景值）。
 * 热启动 onShow 会重放上次启动参数（开发者工具编译参数尤甚），仅扫码族场景
 * 或活动码变化才视为"新入场"，防止普通回前台后被重复分流弹跳（942720 白屏加固）
 */
export function isScanEntryScene(scene?: number): boolean {
  return typeof scene === 'number' && SCAN_ENTRY_SCENES.has(scene)
}

/**
 * 判断是否为门店码（JSON 新格式或 pages/ 旧格式）
 */
export function isStoreQrCode(content: string): boolean {
  const trimmed = content.trim()
  if (trimmed.startsWith('{')) {
    try {
      const json = JSON.parse(trimmed)
      return json.t === 'S' && typeof json.s === 'number'
    } catch {
      return false
    }
  }
  return trimmed.startsWith('pages/store/index')
}

/**
 * 调用微信扫码 API
 */
export async function scanCode(): Promise<string | null> {
  try {
    const res: any = await new Promise((resolve, reject) => {
      uni.scanCode({
        onlyFromCamera: false,
        scanType: ['qrCode'],
        success: resolve,
        fail: reject,
      })
    })
    return res.result?.trim() || null
  } catch (err: any) {
    if (err?.errMsg !== 'scanCode:fail cancel') {
      console.error('扫码失败:', err)
      uni.showToast({ title: '扫码失败', icon: 'none' })
    }
    return null
  }
}
