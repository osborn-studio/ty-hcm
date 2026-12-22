// 工作台列表、原单和规则维护共用同一套业务名称。
import { expect, it } from 'vitest';

import { messages } from '../messages';

// 三种组织页发起业务必须在原工作台具备中英文名称。
it.each([
  ['UPDATE', '更名或负责人调整'],
  ['DISABLE', '停用组织'],
  ['MERGE', '合并组织'],
])('%s 业务标签支持中英文', (business, chinese) => {
  expect(messages['zh-CN'][business as 'CREATE']).toBe(chinese);
  expect(messages['en-US'][business as 'CREATE']).toMatch(/[a-z]/iu);
});

// 负责人及合并字段的可读状态均有中英文，不使用编号兜底。
it.each(['leader', 'leaderCleared', 'leaderUnreadable', 'merge'])(
  '%s 详情标签支持中英文',
  (key) => {
    expect(messages['zh-CN'][key as 'CREATE']).toBeTruthy();
    expect(messages['en-US'][key as 'CREATE']).toMatch(/[a-z]/iu);
  },
);
