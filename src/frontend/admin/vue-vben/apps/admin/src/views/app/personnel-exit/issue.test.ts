// 图46、47的补办、兼岗支援截止和建稿。
import { expect, it } from 'vitest';

import {
  dateProblem,
  draftBody,
  endings,
  issueProblem,
  revisionTarget,
} from './issue';

// 模拟获权的原工作，编号均按文本传输。
const employee = {
  actions: ['exit'],
  employmentVersion: '90071992547409931',
  employmentNo: '0007',
  actionObjects: { exit: 'store-a' },
  latestChange: '2026-12-02',
  locks: [{ from: '2026-12-08', to: '2026-12-10' }],
};
const draft = {
  lastDay: '2026-12-24',
  reason: 'PERSONAL',
  explanation: ' 合成说明 ',
  handovers: [],
};

// 不能以电脑日期截断补办窗口。
it('允许补填过去和最近变动当天，拒绝更早或落在锁定期的日期', () => {
  expect(dateProblem(employee, '2026-12-02')).toBeUndefined();
  expect(dateProblem(employee, '2026-12-01')).toBe('beforeChange');
  expect(dateProblem(employee, '2026-12-08')).toBe('locked');
  expect(dateProblem(employee, '2026-12-10')).toBe('locked');
  expect(dateProblem(employee, '2026-02-30')).toBe('badDate');
});

// 已结束的支援仍按实际变动起日核查。
it('支援开始计为变动，结束不算，回店不算', () => {
  const events = [
    { kind: 'SECONDMENT', from: '2026-12-15', lastDay: '2026-12-25' },
    { kind: 'RETURN', from: '2026-12-26' },
  ];
  expect(dateProblem({ events }, '2026-12-14')).toBe('beforeChange');
  expect(dateProblem({ events }, '2026-12-24')).toBeUndefined();
});

// 已早于最后工作日结束的兼岗。
const part = {
  kind: 'PART_TIME',
  from: '2026-11-01',
  lastDay: '2026-12-20',
  names: { position: '副岗' },
};
// 保留门店名称，跨今日历史和现岗不重复。
it('兼岗较早止日不延长，支援截到最后工作日，补办覆盖已结束记录', () => {
  const support = {
    kind: 'SECONDMENT',
    from: '2026-12-01',
    lastDay: '2026-12-25',
    names: { store: '乙店' },
  };
  const rows = endings(
    { posts: [part], events: [part, support, { kind: 'PRIMARY' }] },
    draft.lastDay,
  );
  expect(rows.map((x) => [x.kind, x.name, x.until])).toEqual([
    ['PART_TIME', '副岗', '2026-12-20'],
    ['SECONDMENT', '乙店', '2026-12-24'],
  ]);
});

// 未完成不妨碍提交，说明和负责人必填。
it('只传员工获权的工作与录入的交接，不伪造系统结论', () => {
  const item = {
    title: '归还钥匙',
    owner: '0003',
    note: '周五办理',
    completed: false,
  };
  const data = { ...draft, handovers: [item] };
  expect(issueProblem(employee, data)).toBeUndefined();
  expect(
    issueProblem(employee, { ...draft, handovers: [{ ...item, owner: '' }] }),
  ).toBe('missingItem');
  expect(draftBody(employee, data)).toEqual({
    ...data,
    explanation: '合成说明',
    objectId: 'store-a',
    employmentNo: '0007',
    expectedVersion: '90071992547409931',
  });
});

// 仅当前行可作为保存或删除定位。
it('禁止缺授权、缺版本或错用工作版本', () => {
  expect(issueProblem({ ...employee, actions: [] }, draft)).toBe('chooseAgain');
  expect(issueProblem({ ...employee, employmentVersion: '' }, draft)).toBe(
    'chooseAgain',
  );
  expect(() => revisionTarget({ caseId: '1' })).toThrow();
  expect(
    revisionTarget({
      caseId: '01',
      revisionId: '02',
      revisionNo: '3',
      version: '04',
    }),
  ).toEqual({
    caseId: '01',
    revisionId: '02',
    revisionNo: '3',
    expectedVersion: '04',
  });
});

// 服务端提供的无止日锁期不能被其他有效日期覆盖。
it('采用当日详情中的最近变动和锁期，永久锁定时任何末日都无效', () => {
  const options = { latestChange: '2026-12-12', lockedThrough: '2026-12-16' };
  const work = { ...employee, exitOptions: options };
  expect(dateProblem(work, '2026-12-11')).toBe('beforeChange');
  expect(dateProblem(work, '2026-12-16')).toBe('locked');
  expect(dateProblem(work, '2026-12-17')).toBeUndefined();
  const exitOptions = { ...options, permanentlyLocked: true };
  expect(issueProblem({ ...employee, exitOptions }, draft)).toBe(
    'permanentLock',
  );
});

// 旧稿或重新校验后候选可能变化。
it('只能保存当前列表中具有姓名的交接人', () => {
  const transfer = {
    title: '钥匙',
    note: '待交',
    completed: false,
    owner: '001',
  };
  const data = { ...draft, handovers: [transfer] };
  const owners = [{ name: '合成同事', owner: '001' }];
  expect(
    issueProblem({ ...employee, exitOptions: { owners } }, data),
  ).toBeUndefined();
  expect(issueProblem({ ...employee, exitOptions: {} }, data)).toBe(
    'missingItem',
  );
  const exitOptions = { owners: [{ owner: '001' }] };
  expect(issueProblem({ ...employee, exitOptions }, data)).toBe('missingItem');
});

// 日期下限只描述实际限制，不能用支援回店日代替开始日。
it('补办展示最近变动和锁定期后的最早日，跨年按日历顺延', async () => {
  const { dateBounds } = await import('./issue');
  const source = {
    exitOptions: { lockedThrough: '2026-12-31', latestChange: '2026-12-28' },
    events: [{ kind: 'SECONDMENT', from: '2026-12-29', lastDay: '2027-01-09' }],
  };
  expect(dateBounds(source)).toEqual({
    first: '2027-01-01',
    change: '2026-12-29',
    lock: '2026-12-31',
  });
  expect(dateBounds({ exitOptions: { permanentlyLocked: true } })).toEqual({
    permanent: true,
  });
  expect(dateBounds({})).toEqual({});
});

// 分段锁与最近变动相交时，最早可填日不能恰好又被选择器禁用。
it('补办日下限跳过相接的两个锁段，保留后续可用的空档', async () => {
  const { dateBounds } = await import('./issue');
  const ranges = [
    { from: '2027-01-01', to: '2027-01-02' },
    { from: '2026-12-31', to: '2026-12-31' },
    { from: '2027-01-06', to: '2027-01-07' },
  ];
  const source = { latestChange: '2026-12-31', locks: ranges };
  expect(dateBounds(source).first).toBe('2027-01-03');
  expect(dateProblem(source, '2027-01-03')).toBeUndefined();
  expect(dateProblem(source, '2027-01-06')).toBe('locked');
});
