// 同一组织和岗位值需要同时覆盖中英文工作台，切换语言不改变保存值。
import { expect, it } from 'vitest';

import { positionTypes } from '../../position/options';
import { messages } from '../locales';
import { orgTypes, statusOptions } from '../options';

// 枚举只取自服务端允许的选项，展示标签不得为空。
it('组织、岗位和状态在两种语言中均有对应标签', () => {
  for (const { label, value } of [
    ...orgTypes,
    ...positionTypes,
    ...statusOptions,
  ]) {
    const chinese = messages['zh-CN'].kind;
    const english = messages['en-US'].kind;
    expect(chinese).toHaveProperty(value, label);
    expect(english).toHaveProperty(value, expect.stringMatching(/[a-z]/iu));
  }
});
