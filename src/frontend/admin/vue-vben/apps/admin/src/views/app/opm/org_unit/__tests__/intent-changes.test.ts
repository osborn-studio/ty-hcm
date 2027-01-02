// 办理前的变化表：停用写启用变停用，更名写路径前后，负责人写现任和拟任。
import type { Row } from '../../../directory/model';

import { expect, it } from 'vitest';

import { intentChanges } from '../intent-changes';

const words = { t: (key: string) => key, w: (key: string) => `w.${key}` };
const row = {
  id: 32,
  leaderId: 7,
  leaderName: '现任',
  history: { pathName: '集团 / 南店' },
} as Row;

it('更名和调整上级写现在与之后的路径', () => {
  const change = { kind: 'RENAME', after: '集团 / 新南店', row } as const;
  expect(intentChanges(change, words)).toEqual([
    { label: 'w.impact.path', before: '集团 / 南店', after: '集团 / 新南店' },
  ]);
});

it('停用和合并写状态变化，合并另写承接组织', () => {
  const stop = {
    label: 'w.impact.status',
    before: 'w.impact.on',
    after: 'w.impact.off',
  };
  const off = { kind: 'DISABLE', after: '集团 / 南店', row } as const;
  expect(intentChanges(off, words)).toEqual([stop]);
  expect(
    intentChanges({ ...off, kind: 'MERGE', target: '集团 / 北店' }, words),
  ).toEqual([
    stop,
    { label: 'target', before: undefined, after: '集团 / 北店' },
  ]);
});

it('新增写现在没有，负责人清空写未配置，读不到姓名不说成没有', () => {
  const made = { kind: 'CREATE', after: '集团 / 新店', row } as const;
  expect(intentChanges(made, words)).toEqual([
    {
      label: 'w.impact.path',
      before: 'w.impact.nothing',
      after: '集团 / 新店',
    },
  ]);
  const lead = {
    kind: 'LEADER',
    after: '集团 / 南店',
    leader: 'noOwner',
    row: { ...row, leaderName: '' },
  } as const;
  expect(intentChanges(lead, words)).toEqual([
    { label: 'leader', before: 'w.unread', after: 'noOwner' },
  ]);
});
