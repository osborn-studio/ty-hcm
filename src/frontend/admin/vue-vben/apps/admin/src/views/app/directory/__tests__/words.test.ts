// 新词条两种语言键名一致，都有内容。
import { expect, it } from 'vitest';

import en from '#/locales/langs/en-US/osOrg.json';
import zh from '#/locales/langs/zh-CN/osOrg.json';

// 展开成「上级.下级」，方便逐条比对。
function keys(value: object, prefix = ''): string[] {
  return Object.entries(value).flatMap(([key, item]) =>
    typeof item === 'string'
      ? [`${prefix}${key}${item.trim() ? '' : '（空）'}`]
      : keys(item, `${prefix}${key}.`),
  );
}

it('中英文词条一一对应', () => {
  expect(keys(en)).toEqual(keys(zh));
  expect(keys(zh).some((key) => key.endsWith('（空）'))).toBe(false);
});
