// 读取样式表里的变量并计算对比度，只给测试用。
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

// 样式表在上一级目录。
const root = dirname(dirname(fileURLToPath(import.meta.url)));

/** 测试环境会把样式引用清空，所以直接读文件原文。 */
export function readCss(name: string) {
  return readFileSync(join(root, name), 'utf8');
}

/** 取一个选择器第一段大括号里的变量，颜色统一成小写六位。 */
export function readBlock(css: string, selector: string) {
  const plain = css.replaceAll(/\/\*[\s\S]*?\*\//g, '');
  const start = plain.indexOf(`${selector} {`);
  if (start === -1) return {};
  const body = plain.slice(
    plain.indexOf('{', start) + 1,
    plain.indexOf('}', start),
  );
  const result: Record<string, string> = {};
  for (const row of body.split(';')) {
    const at = row.indexOf(':');
    if (at === -1) continue;
    const value = row.slice(at + 1).replace('!important', '');
    result[row.slice(0, at).trim()] = long(value.trim().toLowerCase());
  }
  return result;
}

/** 三位写法补成六位，其他内容原样返回。 */
function long(value: string) {
  return /^#[0-9a-f]{3}$/.test(value)
    ? value.replaceAll(/[0-9a-f]/g, '$&$&')
    : value;
}

/** 框架用「色相 饱和度 亮度」三段书写，换回十六进制再比较。 */
export function toHex(triplet = '') {
  const [h = 0, s = 0, l = 0] = (triplet.match(/[\d.]+/g) ?? []).map(Number);
  const amount = (s / 100) * Math.min(l / 100, 1 - l / 100);
  // 按标准公式逐个通道换算。
  const channel = (n: number) => {
    const k = (n + h / 30) % 12;
    const value = l / 100 - amount * Math.max(-1, Math.min(k - 3, 9 - k, 1));
    return Math.round(value * 255)
      .toString(16)
      .padStart(2, '0');
  };
  return `#${channel(0)}${channel(8)}${channel(4)}`;
}

/** 相对亮度，用于对比度。 */
function luminance(hex: string) {
  const [r = 0, g = 0, b = 0] = [1, 3, 5]
    .map((at) => Number.parseInt(hex.slice(at, at + 2), 16) / 255)
    .map((v) => (v <= 0.039_28 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

/** 两个颜色的对比度，缺值按 0 处理，让测试直接失败。 */
export function contrast(a = '', b = '') {
  if (!a.startsWith('#') || !b.startsWith('#')) return 0;
  const [high = 0, low = 0] = [luminance(a), luminance(b)].sort(
    (x, y) => y - x,
  );
  return (high + 0.05) / (low + 0.05);
}
