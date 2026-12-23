/**
 * 扫码枪监听 Composable（预留接口）
 *
 * 扫码枪通常作为 HID（Human Interface Device）键盘设备工作，
 * 会快速输入条码内容并自动附加回车键。
 *
 * 当前实现基于键盘事件监听，通过输入速度区分人工输入和扫码枪输入。
 * 未来可根据具体扫码枪型号扩展：
 * - 串口扫码枪：需要通过 Web Serial API 或后端 WebSocket 中转
 * - USB 扫码枪（配置模式）：可能需要厂商 SDK 或驱动
 * - 蓝牙扫码枪：通常作为蓝牙键盘工作，当前实现已支持
 *
 * @example
 * ```ts
 * const { startListening, stopListening, lastScannedCode } = useBarcodeScanner({
 *   onScan: (code) => {
 *     console.log('扫码成功:', code);
 *   },
 *   prefix: 'HS-',      // 可选：条码前缀过滤
 *   suffix: '\\r',      // 可选：条码后缀（通常是回车）
 *   maxInterval: 50,    // 可选：字符间最大间隔（毫秒）
 *   minLength: 5,       // 可选：最小长度过滤
 * });
 * ```
 */

import { ref, onMounted, onUnmounted } from 'vue';

/**
 * 扫码枪配置选项
 */
export interface BarcodeScannerOptions {
  /** 扫码成功回调 */
  onScan: (code: string) => void;

  /** 条码前缀（用于过滤非目标条码） */
  prefix?: string;

  /** 条码后缀（扫码枪通常自动附加回车） */
  suffix?: string;

  /** 字符间最大间隔时间（毫秒），超过此时间视为人工输入 */
  maxInterval?: number;

  /** 最小条码长度（过滤短输入） */
  minLength?: number;

  /** 是否启用（默认 true） */
  enabled?: boolean;
}

/**
 * 扫码枪监听 Composable
 * @param options 配置选项
 * @returns 扫码枪控制接口
 */
export function useBarcodeScanner(options: BarcodeScannerOptions) {
  const {
    onScan,
    prefix = '',
    suffix = '',
    maxInterval = 50,
    minLength = 5,
    enabled = true,
  } = options;

  // 最近一次扫码结果
  const lastScannedCode = ref<string>('');

  // 是否正在监听
  const isListening = ref(false);

  // 缓冲区和时间戳
  let buffer = '';
  let lastKeyTime = 0;
  // Shift 键状态跟踪（某些扫码枪可能使用 Shift 组合键，预留扩展）
  let isShiftPressed = false;
  void isShiftPressed; // 当前未使用，避免 TS6133 错误

  /**
   * 键盘按下事件处理
   */
  function handleKeyDown(event: KeyboardEvent) {
    // 记录 Shift 键状态（某些扫码枪会使用 Shift 组合键）
    if (event.key === 'Shift') {
      isShiftPressed = true;
      return;
    }

    // 回车键：触发扫码完成
    if (event.key === 'Enter') {
      event.preventDefault();
      processBuffer();
      return;
    }

    // 忽略控制键
    if (event.key.length > 1 && event.key !== 'Shift') {
      return;
    }

    const currentTime = Date.now();

    // 检测输入速度（扫码枪输入极快，通常 < 50ms/字符）
    if (buffer.length > 0) {
      const interval = currentTime - lastKeyTime;
      if (interval > maxInterval) {
        // 间隔过长，清空缓冲区（视为人工输入）
        buffer = '';
      }
    }

    // 添加到缓冲区
    buffer += event.key;
    lastKeyTime = currentTime;
  }

  /**
   * 键盘释放事件处理
   */
  function handleKeyUp(event: KeyboardEvent) {
    if (event.key === 'Shift') {
      isShiftPressed = false;
    }
  }

  /**
   * 处理缓冲区内容
   */
  function processBuffer() {
    let code = buffer;

    // 清空缓冲区
    buffer = '';

    // 长度过滤
    if (code.length < minLength) {
      return;
    }

    // 前缀过滤
    if (prefix && !code.startsWith(prefix)) {
      return;
    }

    // 移除前缀
    if (prefix) {
      code = code.slice(prefix.length);
    }

    // 移除后缀
    if (suffix && code.endsWith(suffix)) {
      code = code.slice(0, -suffix.length);
    }

    // 更新最近扫码结果
    lastScannedCode.value = code;

    // 触发回调
    onScan(code);
  }

  /**
   * 开始监听扫码枪输入
   */
  function startListening() {
    if (isListening.value || !enabled) {
      return;
    }

    window.addEventListener('keydown', handleKeyDown);
    window.addEventListener('keyup', handleKeyUp);
    isListening.value = true;

    console.log('[BarcodeScanner] 开始监听扫码枪输入');
  }

  /**
   * 停止监听扫码枪输入
   */
  function stopListening() {
    if (!isListening.value) {
      return;
    }

    window.removeEventListener('keydown', handleKeyDown);
    window.removeEventListener('keyup', handleKeyUp);
    isListening.value = false;

    // 清空缓冲区
    buffer = '';
    lastKeyTime = 0;

    console.log('[BarcodeScanner] 停止监听扫码枪输入');
  }

  /**
   * 清空最近扫码结果
   */
  function clearLastScannedCode() {
    lastScannedCode.value = '';
  }

  // 组件挂载时自动开始监听
  onMounted(() => {
    if (enabled) {
      startListening();
    }
  });

  // 组件卸载时自动停止监听
  onUnmounted(() => {
    stopListening();
  });

  return {
    /** 最近一次扫码结果 */
    lastScannedCode,
    /** 是否正在监听 */
    isListening,
    /** 开始监听 */
    startListening,
    /** 停止监听 */
    stopListening,
    /** 清空最近扫码结果 */
    clearLastScannedCode,
  };
}

/**
 * 扫码枪型号配置预设（预留）
 *
 * 未来确定扫码枪型号后，可在此处添加预设配置
 */
export const SCANNER_PRESETS = {
  /**
   * 通用 USB 扫码枪（HID 键盘模式）
   * 大多数 USB 扫码枪默认工作模式
   */
  GENERIC_USB: {
    name: '通用USB扫码枪',
    prefix: '',
    suffix: '',
    maxInterval: 50,
    minLength: 5,
  },

  /**
   * 带前缀的扫码枪（示例）
   * 某些扫码枪可配置输出前缀
   */
  PREFIX_HS: {
    name: 'HS前缀扫码枪',
    prefix: 'HS-',
    suffix: '',
    maxInterval: 50,
    minLength: 8,
  },

  /**
   * 蓝牙扫码枪（示例）
   * 蓝牙扫码枪通常作为蓝牙键盘工作
   */
  BLUETOOTH: {
    name: '蓝牙扫码枪',
    prefix: '',
    suffix: '',
    maxInterval: 80, // 蓝牙可能有更大延迟
    minLength: 5,
  },

  // 未来可添加更多型号...
  // SERIAL_PORT: { ... },  // 串口扫码枪
  // VENDOR_SDK: { ... },  // 厂商SDK扫码枪
};
