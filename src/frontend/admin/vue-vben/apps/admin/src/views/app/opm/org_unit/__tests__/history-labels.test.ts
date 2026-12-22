// 业务类别独立于 Holo 行政类型，历史责任与原路径必须来自当时的版本。
import { expect, it } from 'vitest';

import { effectivePeriod, historyCell } from '../history';
import { historyLabels } from '../history-labels';

it('所有组织类别、核准动作都支持中英文', () => {
  for (const labels of Object.values(historyLabels)) {
    for (const action of ['CREATE', 'UPDATE', 'MOVE', 'MERGE', 'DISABLE'])
      expect(labels.orgActions).toHaveProperty(action, expect.any(String));
    for (const kind of [
      'GROUP',
      'SINGLE',
      'BRAND',
      'COMPANY',
      'STORE',
      'DEPARTMENT',
      'STALL',
    ])
      expect(labels.orgKinds).toHaveProperty(kind, expect.any(String));
  }
});
it('按企业日展示含起日、不含止日的期间，空止日标为长期', () => {
  expect(effectivePeriod('2025-01-01', '2026-01-01')).toBe(
    '2025-01-01 至 2025-12-31',
  );
  expect(effectivePeriod('2025-01-01')).toBe('自 2025-01-01 起长期有效');
});
it('业务分类、品牌、责任人、完整路径不得使用通用部门类型或当前树重算', () => {
  const row = {
    type: 'TEAM',
    brandName: '茶',
    leaderId: 17,
    leaderName: '李店长',
    history: { brand: '茶', kind: 'STORE', pathName: '甲 / 南店' },
  };
  const t = (key: string) => key;
  expect(historyCell(row, 'orgCategory', t)).toBe('orgKinds.STORE');
  expect(historyCell(row, 'orgBrand', t)).toBe('茶');
  expect(historyCell(row, 'orgOwner', t)).toBe('李店长');
  expect(historyCell(row, 'orgPath', t)).toBe('甲 / 南店');
});

it('首个失效日不显示为有效日，负责人缺失与未配置分开', () => {
  const t = (key: string) => key;
  expect(effectivePeriod('2026-11-07', '2026-12-20')).toBe(
    '2026-11-07 至 2026-12-19',
  );
  expect(historyCell({ leaderId: 18, leaderName: '' }, 'orgOwner', t)).toBe(
    '暂时无法读取',
  );
  expect(historyCell({ leaderId: 0, leaderName: '' }, 'orgOwner', t)).toBe(
    '未配置',
  );
});
