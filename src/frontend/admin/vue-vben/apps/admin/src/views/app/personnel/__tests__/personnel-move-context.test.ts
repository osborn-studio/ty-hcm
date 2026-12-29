// 跨页只交接一次名册定位，刷新、换账、撤权不能恢复原查询。
import { expect, it, vi } from 'vitest';

import { clearPersonnel } from '../../../../stores/personnel';
import { forgetRoster, rememberDaily, takeDaily } from '../roster-context';

// 仅替换统一入口，清场使用真实的人事代次。
vi.mock('#/api', () => import('../../../../stores/personnel'));

// 测试原查询包含公司日、筛选与绑定行。
const query = {
  day: '2026-03-01',
  snapshot: 's',
  page: 3,
  size: 20,
  search: '0017',
  tab: 'ACTIVE',
  filters: { store: '8' },
};

// 名册跳转时复制原条件，不让列表后续操作改写。
it.each(['move', 'regularize', 'exit', 'rehire', 'profile'])(
  '按动作和行一次性交接 %s',
  (kind) => {
    const source = { ...query, filters: { ...query.filters } };
    rememberDaily(kind, source, 'a');
    source.filters.store = '1';
    expect(takeDaily(kind, 'a')).toEqual({ ...query, key: 'a' });
    expect(takeDaily(kind, 'a')).toBeUndefined();
  },
);

// 跳转错误或信息不完整不恢复旧人。
it('错人、错动作、缺快照或缺日期不可使用', () => {
  rememberDaily('move', query, 'a');
  expect(takeDaily('move', 'b')).toBeUndefined();
  expect(takeDaily('move', 'a')).toBeUndefined();
  rememberDaily('move', query, 'a');
  expect(takeDaily('exit', 'a')).toBeUndefined();
  // 空条件不得回退到今天或新快照。
  for (const patch of [{ day: '' }, { snapshot: '' }]) {
    rememberDaily('move', { ...query, ...patch }, 'a');
    expect(takeDaily('move', 'a')).toBeUndefined();
  }
});

// 退出、撤权或主动清场后即使键相同也不可恢复。
it('统一清场立即释放未消费的定位', () => {
  for (const clear of [clearPersonnel, forgetRoster]) {
    rememberDaily('exit', query, 'a');
    clear();
    expect(takeDaily('exit', 'a')).toBeUndefined();
  }
});
