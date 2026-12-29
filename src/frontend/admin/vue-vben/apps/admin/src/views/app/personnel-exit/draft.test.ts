// 图46已保存的交接项目不允许改回。
import { expect, it } from 'vitest';

import { copyDraft, protectedItem, sameDraft } from './draft';

const item = {
  title: '归还钥匙',
  owner: '0002',
  note: '已归还',
  completed: true,
};
const source = {
  lastDay: '2026-12-24',
  reason: 'OTHER',
  explanation: '合成说明',
  handovers: [item],
};

// 与本次输入独立的已保存稿。
it('已完成保存后锁住原条目，不可删改', () => {
  const mine = copyDraft(source);
  expect(sameDraft(source, mine)).toBe(true);
  expect(protectedItem(source, 0)).toBe(true);
  expect(protectedItem(source, 1)).toBe(false);
  const copy = mine.handovers[0];
  if (!copy) throw new Error('缺少原交接项');
  copy.completed = false;
  expect(sameDraft(source, mine)).toBe(false);
  expect(source.handovers[0]?.completed).toBe(true);
});

// 改了输入不丢已选的姓名和授权。
it('空草稿互不共享', () => {
  const first = copyDraft();
  first.handovers.push(item);
  expect(copyDraft().handovers).toEqual([]);
});
