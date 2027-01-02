// 先做哪件：逾期、今天到期、挡住别人、最早到期，依次往后排。
import type { TodayItem } from '../rows';

import { expect, it } from 'vitest';

import { arrange, dayIn, urgency } from '../order';

const today = '2027-01-02'; // 虚构业务日

// 虚构事项，只写排序要用的。
function item(id: string, over: Partial<TodayItem> = {}): TodayItem {
  return {
    id,
    group: 'do',
    task: 'verify',
    matter: 'ENTRY',
    dated: 'entry',
    to: { name: 'PersonnelEntry' },
    ...over,
  };
}

it('先逾期，再今天，再挡住别人，再最早到期，没日期的最后', () => {
  const plan = arrange(
    [
      item('没日期'),
      item('后天', { day: '2027-01-04' }),
      item('明天', { day: '2027-01-03' }),
      item('审批', { day: '2027-02-01', group: 'approve', task: 'approve' }),
      item('今天', { day: today }),
      item('逾期', { day: '2026-12-30' }),
    ],
    today,
  );
  expect(plan.first?.item.id).toBe('逾期');
  expect(plan.first?.why).toBe('late');
  expect(plan.approve.map((row) => row.id)).toEqual(['审批']);
  expect(plan.todo.map((row) => row.id)).toEqual([
    '今天',
    '明天',
    '后天',
    '没日期',
  ]);
});

it('蓝块里的事不重复列，但算进总数和批准、处理件数', () => {
  const plan = arrange(
    [
      item('批', { group: 'approve', task: 'approve' }),
      item('办', { day: '2027-01-20' }),
      item('等', { group: 'wait', task: 'wait', day: '2026-12-01' }),
    ],
    today,
  );
  expect(plan.first).toMatchObject({ item: { id: '批' }, why: 'blocks' });
  expect(plan.approve).toEqual([]);
  expect(plan.counts).toEqual({ approve: 1, late: 0, mine: 2, todo: 1 });
  expect(plan.wait.map((row) => row.id)).toEqual(['等']);
});

it('没有等我的事就没有蓝块', () => {
  expect(arrange([item('等', { group: 'wait' })], today).first).toBeUndefined();
});

it('紧急程度按业务日算，三天内算快到期', () => {
  expect(urgency(item('a', { day: '2026-12-30' }), today)).toEqual({
    days: 3,
    kind: 'late',
  });
  expect(urgency(item('a', { day: today }), today).kind).toBe('now');
  expect(urgency(item('a', { day: '2027-01-05' }), today)).toEqual({
    days: 3,
    kind: 'soon',
  });
  expect(urgency(item('a', { day: '2027-01-06' }), today).kind).toBe('later');
  // 没有业务日或已离职只剩交接时，不判断逾期。
  expect(urgency(item('a', { day: '2026-12-30' })).kind).toBe('none');
  expect(
    urgency(item('a', { day: '2026-12-30', task: 'handover' }), today).kind,
  ).toBe('none');
});

it('今天按公司时区算，时区不对就不猜', () => {
  const at = new Date('2027-01-01T20:00:00Z');
  expect(dayIn('Asia/Shanghai', at)).toBe('2027-01-02');
  expect(dayIn('America/Los_Angeles', at)).toBe('2027-01-01');
  expect(dayIn('不存在的时区', at)).toBeUndefined();
  expect(dayIn(undefined, at)).toBeUndefined();
});
