// 资料权限和账套两处用到的新词条，中英两份都要有。
import { expect, it } from 'vitest';

import en from '../../../../../locales/langs/en-US/osAccess.json';
import zh from '../../../../../locales/langs/zh-CN/osAccess.json';

// 两个目录的全部页面源码。
const sources = {
  ...import.meta.glob<string>('../*.vue', {
    eager: true,
    import: 'default',
    query: '?raw',
  }),
  ...import.meta.glob<string>('../../../books/*.vue', {
    eager: true,
    import: 'default',
    query: '?raw',
  }),
};

it('页面里写到的词条在两种语言里都有内容', () => {
  const used = Object.values(sources).flatMap((text) =>
    [...text.matchAll(/osAccess\.(books|fields)\.(\w+)/g)].map(
      ([, group, key]) => [group, key] as ['books' | 'fields', string],
    ),
  );
  expect(used.length).toBeGreaterThan(0);
  // 只取这两个分区核对，别的分区可以有更深的层级。
  for (const words of [zh, en])
    for (const [group, key] of used) {
      const part: Record<string, string> = words[group];
      expect(part[key], `${group}.${key}`).toBeTruthy();
    }
});
