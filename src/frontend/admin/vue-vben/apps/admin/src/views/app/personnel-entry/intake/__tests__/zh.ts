// 测试直接用中文词条，断言的就是用户看到的字。
type Words = { [key: string]: string | Words };

// 一次读入全部中文词条，文件名就是词条的第一段。
const files = import.meta.glob<Words>(
  '../../../../../locales/langs/zh-CN/*.json',
  { eager: true, import: 'default' },
);
const words: Words = Object.fromEntries(
  Object.entries(files).map(([path, value]) => [
    path.slice(path.lastIndexOf('/') + 1, -'.json'.length),
    value,
  ]),
);

// 找不到词条时原样返回键名，测试能直接看出缺了哪一条。
function find(key: string) {
  let value: string | undefined | Words = words;
  for (const part of key.split('.'))
    value = typeof value === 'object' ? value[part] : undefined;
  return typeof value === 'string' ? value : key;
}

// 和正式翻译函数一样按花括号换入内容。
export function $t(key: string, data: Record<string, unknown> = {}) {
  return find(key).replaceAll(/\{(\w+)\}/g, (_, name: string) =>
    String(data[name] ?? ''),
  );
}
