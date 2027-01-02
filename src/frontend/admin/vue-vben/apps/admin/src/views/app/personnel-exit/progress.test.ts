// 离职步骤和交接进度：走到哪一步、办了什么、还差谁的。
import { expect, it } from 'vitest';

import { exitSteps, handoverSummary, ownerText } from './progress';

// 只取每一步的状态。
function states(row: Parameters<typeof exitSteps>[0]) {
  return exitSteps(row).map((step) => step.state);
}

it.each([
  [{ progress: '待提交' }, 0],
  [{ progress: '审批中' }, 1],
  [{ progress: '审批卡住' }, 1],
  [{ effectiveOn: '2027-01-08', progress: '待离职', today: '2027-01-08' }, 2],
  [{ effectiveOn: '2027-01-08', progress: '待离职', today: '2027-01-09' }, 3],
  [{ effectiveOn: '2027-01-08', progress: '没办成', today: '2027-01-09' }, 3],
])('%o 走到第 %i 步', (row, now) => {
  const result = states(row);
  expect(result).toHaveLength(4);
  expect(result.indexOf('now')).toBe(now);
  expect(result.filter((x) => x === 'done')).toHaveLength(now);
});

it('已离职四步都办完，取消和正在核对结果时不画步骤', () => {
  expect(new Set(states({ progress: '已离职' }))).toEqual(new Set(['done']));
  expect(states({ progress: '已取消' })).toEqual([]);
  expect(states({ progress: '正在核对结果' })).toEqual([]);
  expect(states({})).toEqual([]);
});

it('没有公司今天的日期时停在等最后工作日，不推算已经过了', () => {
  expect(states({ effectiveOn: '2027-01-08', progress: '待离职' })[2]).toBe(
    'now',
  );
});

it('交接分成办完的和还差的，还差的写出负责人，更正前的旧记录不重复算', () => {
  const rows = [
    { state: 'CLOSED', title: '工作服' },
    { state: 'NOT_APPLICABLE', title: '钥匙' },
    { owner: '合成乙', state: 'PENDING', title: '电脑' },
    { state: 'UNKNOWN', title: '工资结清' },
    { state: 'PENDING', title: '旧记录' },
  ];
  const items = [{}, {}, {}, {}, { superseded: true }];
  expect(handoverSummary(rows, items)).toEqual({
    done: 2,
    left: [rows[2], rows[3]],
  });
});

it('没有权限看负责人时不写，有权限但没填时才说没有写', () => {
  expect(ownerText([{}, {}], {})).toBe('');
  const [named, blank] = [{ owner: '合成乙' }, {}];
  const rows = [named, blank];
  expect(ownerText(rows, named)).toBe('osMoves.exitEdit.owner');
  expect(ownerText(rows, blank)).toBe('osMoves.exitEdit.noOwner');
});
