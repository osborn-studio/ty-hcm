// src/frontend/app/src/utils/qrcode.ts
// 微信小程序二维码绘制适配器：显式注入 canvas context，避免第三方库误判组件作用域
import drawQrcode from 'weapp-qrcode'

/** 微信小程序 canvas 1d 绘图上下文。 */
export type QrCanvasContext = ReturnType<typeof uni.createCanvasContext>

/** 二维码绘制失败原因。 */
export type QrDrawFailureReason = 'EMPTY_TEXT' | 'CONTEXT_UNAVAILABLE' | 'DRAW_FAILED'

/** 二维码绘制参数。 */
export interface QrDrawOptions {
  /** canvas 的唯一标识。 */
  canvasId: string
  /** 二维码承载文本。 */
  text: string
  /** 二维码逻辑宽度。 */
  width: number
  /** 二维码逻辑高度。 */
  height: number
  /** 二维码前景色。 */
  foreground?: string
  /** 二维码背景色。 */
  background?: string
}

/** 二维码绘图库参数。 */
interface QrLibraryOptions {
  /** 已就绪的 canvas context。 */
  ctx: QrCanvasContext
  /** 二维码承载文本。 */
  text: string
  /** 二维码逻辑宽度。 */
  width: number
  /** 二维码逻辑高度。 */
  height: number
  /** 二维码前景色。 */
  foreground: string
  /** 二维码背景色。 */
  background: string
}

/** 可替换的绘制依赖，供小程序运行时和单元测试共同使用。 */
export interface QrDrawDependencies {
  /** 创建指定 canvas 的绘图上下文。 */
  createContext: (canvasId: string) => QrCanvasContext | undefined
  /** 调用底层二维码绘图库。 */
  draw: (options: QrLibraryOptions) => void
}

/** 二维码绘制结果。 */
export interface QrDrawResult {
  /** 是否已成功提交绘制命令。 */
  ok: boolean
  /** 实际写入二维码的规范化文本。 */
  text: string
  /** 绘制失败原因。 */
  reason?: QrDrawFailureReason
}

/** 生产环境默认绘制依赖。 */
const defaultDependencies: QrDrawDependencies = {
  createContext: (canvasId) => uni.createCanvasContext(canvasId),
  draw: (options) => drawQrcode(options),
}

/** 创建二维码绘制失败结果。 */
function failedResult(reason: QrDrawFailureReason, text: string): QrDrawResult {
  return { ok: false, reason, text }
}

/** 使用已就绪 context 提交二维码绘制命令。 */
function drawWithContext(
    options: QrDrawOptions,
    text: string,
    ctx: QrCanvasContext,
    dependencies: QrDrawDependencies,
): QrDrawResult {
    try {
        // 显式传入 context，禁止底层库再次猜测微信组件作用域
        dependencies.draw({
            ctx,
            text,
            width: options.width,
            height: options.height,
            foreground: options.foreground || '#FF6B35',
            background: options.background || '#ffffff',
        })
        return { ok: true, text }
    } catch (error) {
        // 记录底层绘制异常，供页面决定是否重试或降级
        console.error('[qrcode] 二维码绘制失败', error)
        return failedResult('DRAW_FAILED', text)
    }
}

/** 在微信小程序 canvas 上绘制二维码。 */
export function drawCanvasQr(
    options: QrDrawOptions,
    dependencies: QrDrawDependencies = defaultDependencies,
): QrDrawResult {
    // 规范化二维码内容，防止首尾空白导致医生端查询失败
    const text = options.text.trim()
    if (!text) {
        console.error('[qrcode] 二维码内容为空')
        return failedResult('EMPTY_TEXT', text)
    }

    // 先显式获取 context，context 不存在时禁止调用底层绘图库
    const ctx = dependencies.createContext(options.canvasId)
    if (!ctx) {
        console.error('[qrcode] canvas context 不可用')
        return failedResult('CONTEXT_UNAVAILABLE', text)
    }
    return drawWithContext(options, text, ctx, dependencies)
}

/**
 * 用 weapp-qrcode 直接从文本内容生成二维码绘制到 canvas（无需下载远程图片）。
 * 适用于券码等场景：QR 内容 = JSON 结构，前端直接拼装，不依赖 OSS 域名白名单。
 * @param canvasId canvas-id
 * @param text QR 码内容文本
 * @param size 绘制尺寸（rpx 逻辑像素），默认 160
 * @returns 成功 true；失败 false
 */
export function drawTextQrToCanvas(
    canvasId: string,
    text: string,
    size = 160,
): boolean {
    try {
        drawQrcode({
            canvasId,
            text,
            width: size,
            height: size,
            foreground: '#000000',
            background: '#ffffff',
        })
        return true
    } catch (err) {
        console.error('绘制文本二维码失败:', err)
        return false
    }
}

/**
 * 格式化凭码（8 位数字分两组 4-4 显示，便于人眼辨认）。
 */
export function formatVerifyCode(code: string): string {
    if (!code || code.length !== 8) return code
    return `${code.slice(0, 4)} ${code.slice(4, 8)}`
}
