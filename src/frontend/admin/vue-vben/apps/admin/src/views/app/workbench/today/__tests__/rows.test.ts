// 今日的分类只看服务端给的进度和动作，不按角色猜。
import { expect, it } from 'vitest';

import { deskItems, listItems, merge } from '../rows';

const day = '2027-01-02'; // 虚构业务日

// 虚构入职行，缺省为等员工填写。
function entry(over: object = {}) {
  return {
    caseId: '13',
    employeeName: '虚构甲',
    storeName: '一店',
    positionName: '店员',
    effectiveOn: day,
    progress: '待填写',
    tab: '等员工',
    waiting: '员工本人',
    situation: '填写资料，待补：银行卡号',
    actions: ['BY_HR', 'VIEW'],
    ...over,
  };
}

// 只取分类和要做的事。
function sort(row: object, kind: 'entry' | 'exit' | 'move' = 'entry') {
  const [item] = listItems(kind, [row], day);
  return item && [item.group, item.task];
}

it('入职：轮到我才算我的事，只能看或能改日期的算等别人', () => {
  expect(sort(entry())).toEqual(['wait', 'wait']);
  expect(
    sort(entry({ tab: '等 HR 核验', actions: ['VERIFY', 'CANCEL', 'VIEW'] })),
  ).toEqual(['do', 'verify']);
  expect(sort(entry({ actions: ['SUBMIT', 'VERIFY'] }))).toEqual([
    'do',
    'submit',
  ]);
  expect(sort(entry({ actions: ['EDIT', 'DELETE'] }))).toEqual(['do', 'edit']);
  expect(sort(entry({ actions: ['REVIEW_NAME'] }))).toEqual(['do', 'name']);
  expect(sort(entry({ actions: ['VERIFY_DATE'] }))).toEqual(['do', 'lock']);
});

it('到岗：到了日子才算我的事，没到日子算等别人', () => {
  const arrival = { tab: '待到岗', progress: '待到岗' };
  expect(
    sort(entry({ ...arrival, actions: ['MISMATCH', 'ARRIVED', 'VIEW'] })),
  ).toEqual(['do', 'arrive']);
  expect(
    sort(
      entry({ ...arrival, effectiveOn: '2027-01-09', actions: ['MISMATCH'] }),
    ),
  ).toEqual(['wait', 'wait']);
});

it('结果还在核对、等本人重新确认时不催我处理', () => {
  expect(
    sort(entry({ progress: '正在核对结果', actions: ['QUERY', 'EDIT'] })),
  ).toEqual(['wait', 'wait']);
  expect(
    sort(entry({ situation: '等本人重新确认', actions: ['EDIT_PROXY'] })),
  ).toEqual(['wait', 'wait']);
});

it('异动和离职：确认生效、确认离职是我的事，办完的不列', () => {
  const ready = { tab: '待生效', progress: '待生效', actions: ['APPLY'] };
  expect(sort(entry(ready), 'move')).toEqual(['do', 'apply']);
  const leave = { tab: '待离职', progress: '待离职' };
  expect(sort(entry({ ...leave, actions: ['CONFIRM_EXIT'] }), 'exit')).toEqual([
    'do',
    'exit',
  ]);
  expect(
    sort(entry({ ...leave, actions: ['RESCHEDULE_EXIT'] }), 'exit'),
  ).toEqual(['wait', 'wait']);
  // 三类单据办完或取消后都不再出现。
  for (const tab of ['已入职', '已生效', '已取消'])
    expect(sort(entry({ tab, progress: tab }))).toBeUndefined();
});

it('离职后交接没办完才留着，办完和没有交接的不列', () => {
  const left = { tab: '已离职', progress: '已离职' };
  const [item] = listItems('exit', [entry({ ...left, handover: '2/7' })], day);
  expect(item).toMatchObject({
    group: 'wait',
    task: 'handover',
    handover: { done: '2', total: '7' },
  });
  expect(sort(entry({ ...left, handover: '7/7' }), 'exit')).toBeUndefined();
  expect(sort(entry({ ...left, handover: '0/0' }), 'exit')).toBeUndefined();
  expect(sort(entry(left), 'exit')).toBeUndefined();
});

it('审批卡住时，有处置动作的人才算我的事', () => {
  const stuck = { tab: '审批中', progress: '审批卡住' };
  expect(sort(entry({ ...stuck, actions: ['REASSIGN'] }))).toEqual([
    'do',
    'stuck',
  ]);
  expect(sort(entry({ ...stuck, actions: ['WITHDRAW'] }))).toEqual([
    'wait',
    'wait',
  ]);
});

it('待办按要我做什么归类，审批和接收进等你批准', () => {
  const ticket = { caseId: '18', kind: 'ENTRY', title: '员工入职' };
  const tasks = ['审批', '确认接收', '核对同名员工', '核对银行卡'].map(
    (requiredAction, index) =>
      deskItems([{ ...ticket, caseId: String(index), requiredAction }])[0],
  );
  expect(tasks.map((item) => [item?.group, item?.task])).toEqual([
    ['approve', 'approve'],
    ['approve', 'receive'],
    ['do', 'name'],
    ['do', 'card'],
  ]);
});

it('卡住的单据带页签和单号，普通待办只带单号', () => {
  const row = { caseId: '16', kind: 'ENTRY', requiredAction: '处理受阻单据' };
  expect(deskItems([row], true)[0]).toMatchObject({
    task: 'stuck',
    to: { name: 'PersonnelPending', query: { tab: 'blocked', caseId: '16' } },
  });
  expect(deskItems([{ caseId: '18', requiredAction: '审批' }])[0]?.to).toEqual({
    name: 'PersonnelPending',
    query: { caseId: '18' },
  });
});

it('变更内容和情况说明不进今日，里面可能有工资和证件', () => {
  const secret = { content: '基本工资 8000 → 9000', situation: '证件 1234' };
  const items = [
    ...deskItems([{ caseId: '1', requiredAction: '审批', ...secret }]),
    ...listItems('move', [entry(secret)], day),
  ];
  expect(JSON.stringify(items)).not.toMatch(/8000|9000|1234/);
});

it('同一张单只列一次，保留待办里的那条', () => {
  const desk = deskItems([{ caseId: '18', requiredAction: '审批' }]);
  const list = listItems(
    'entry',
    [entry({ caseId: '18', actions: ['VIEW'] }), entry()],
    day,
  );
  expect(merge([desk, list]).map((item) => [item.id, item.task])).toEqual([
    ['case:18', 'approve'],
    ['case:13', 'wait'],
  ]);
});

it('没有单号的独立核对各列各的，不互相顶掉', () => {
  const cards = deskItems([
    { caseId: '0', kind: 'CARD', resultRef: '5', requiredAction: '核对银行卡' },
    { caseId: '0', kind: 'CARD', resultRef: '6', requiredAction: '核对银行卡' },
  ]);
  expect(merge([cards])).toHaveLength(2);
});
