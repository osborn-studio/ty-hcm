// 第一次打开用浅色，之后沿用本人的选择。
import { StorageManager } from '@vben/utils';

/** 读取本人上次选的浅深色。没有选过或内容不认识时用浅色。 */
export function savedMode(namespace: string) {
  const saved = new StorageManager({ prefix: namespace }).getItem<string>(
    'preferences-theme',
  );
  return saved === 'dark' ? 'dark' : 'light';
}
