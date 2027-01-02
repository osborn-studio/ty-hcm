// 中英文词条一一对应，少一条页面上就会露出键名。
import { expect, it } from 'vitest';

import en from '#/locales/langs/en-US/osToday.json';
import zh from '#/locales/langs/zh-CN/osToday.json';

// 展开成「上级.下级」的键名。
function keys(value: object, prefix = ''): string[] {
  return Object.entries(value).flatMap(([key, child]) =>
    typeof child === 'object'
      ? keys(child, `${prefix}${key}.`)
      : [`${prefix}${key}`],
  );
}

it('两边键名一致，没有空词条', () => {
  expect(keys(en).sort()).toEqual(keys(zh).sort());
  expect(JSON.stringify([en, zh])).not.toContain('""');
});

it('每件要做的事都有标题和按钮文字', () => {
  expect(Object.keys(zh.task).sort()).toEqual(Object.keys(zh.go).sort());
});
