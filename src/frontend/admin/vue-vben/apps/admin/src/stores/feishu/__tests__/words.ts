// 测试里用真实中文词条渲染，核对员工实际看到的文字。
import agent from '#/locales/langs/zh-CN/agent.json';
import feishu from '#/locales/langs/zh-CN/feishu.json';
import password from '#/locales/langs/zh-CN/password.json';

const words = { agent, feishu, password }; // 三组词条都用真实文字

/** 按词条名取文字并填入内容。其他词条原样返回名称，缺词条返回空。 */
export function $t(key: string, values: Record<string, unknown> = {}) {
  if (!/^(?:agent|feishu|password)\./.test(key)) return key;
  let node: unknown = words;
  for (const part of key.split('.'))
    node = (node as Record<string, unknown>)?.[part];
  return String(node ?? '').replaceAll(/\{(\w+)\}/g, (_, name) =>
    String(values[name]),
  );
}
