// 图 38、39 用两份合成档案验证合拆方向、限制与核实。
import { expect, it } from 'vitest';

import {
  blocker,
  cardResults,
  decide,
  openInput,
  originalRows,
  ownerProblem,
  proof,
  withTemporary,
} from '../pair';

// 名册工作只传永久档案定位，工号仅用于显示。
const person = {
  personNo: 'P1',
  recordObjectId: '07',
  splitRevisions: { P2: '003' },
};
const other = { personNo: 'P2' };
const reason = '合成核实';

it('选保留档案决定方向，拆回带原修订', () => {
  expect(openInput(person, other, 'keepOther', reason)).toEqual({
    fromNumber: 'P1',
    toNumber: 'P2',
    objectId: '07',
    kind: 'MERGE',
    reason,
  });
  expect(openInput(person, other, 'keepHere', reason)?.toNumber).toBe('P1');
  expect(openInput(person, other, 'split', reason)).toMatchObject({
    fromNumber: 'P1',
    toNumber: 'P2',
    kind: 'SPLIT',
    mergeRevisionId: '003',
  });
  expect(
    openInput(person, { personNo: 'P3' }, 'split', reason),
  ).toBeUndefined();
  expect(openInput(person, person, 'keepHere', reason)).toBeUndefined();
});

// 同一公司两边都在职不能通过选择保留份规避。
const job = {
  staffNumber: '0007',
  active: true,
  company: 'a',
  validFrom: '2020-01-01',
};
const fromArchive = { jobs: [job], activeBindings: ['01'] };
const toArchive = { jobs: [{ ...job, staffNumber: '0008', company: 'b' }] };
const pair = {
  kind: 'MERGE',
  fromArchive,
  toArchive,
  fromUse: 'AVAILABLE',
  toUse: 'PURGED',
};

it('两卡不同、同公司在职、已有合并、缺少接替人都不能送审', () => {
  expect(blocker(pair)).toBeUndefined();
  expect(blocker({ ...pair, toArchive: fromArchive })).toBe('sameCompany');
  expect(blocker(pair, 'cards')).toBe('cards');
  expect(blocker(pair, 'merged')).toBe('merged');
  expect(blocker(pair, 'manager')).toBe('manager');
});

// 首批不能重分原始工作或绑定。
it('撤销须逐条选择，选错时给出原工号，少选不能提交', () => {
  const rows = originalRows({ ...pair, kind: 'SPLIT' });
  expect(rows).toHaveLength(3);
  expect(ownerProblem(rows, {})).toEqual({ missing: true });
  const chosen = Object.fromEntries(rows.map((row) => [row.key, row.side]));
  expect(ownerProblem(rows, chosen)).toBeUndefined();
  const first = rows[0];
  if (!first) throw new Error('缺少原记录');
  chosen[first.key] = 'TO';
  expect(ownerProblem(rows, chosen)).toMatchObject({ staff: '0007' });
});

// 不能因无原件而跳过实际本人和归属核实。
const checked = { ...proof(), verified: true, history: true, register: true };
it('仅能选择可用且正确的原件，核实不全或有变更未证明时禁止提交', () => {
  const from = { ...checked, correct: true };
  expect(decide(pair, from, checked, 'FROM')).toBe(true);
  expect(decide(pair, from, checked, 'TO')).toBe(false);
  expect(decide(pair, from, checked, 'RECORD_ONLY')).toBe(false);
  expect(decide(pair, checked, checked, 'RECORD_ONLY')).toBe(true);
  expect(decide(pair, checked, proof(), 'RECORD_ONLY')).toBe(false);
  expect(
    decide(pair, checked, { ...checked, changed: true }, 'RECORD_ONLY'),
  ).toBe(false);
});

// 核对无论成功失败，临时输入均立即离开页面和传入对象。
it.each([true, false])('临时号码核对结束清空，成功状态 %s', async (ok) => {
  const input = { temporaryNumber: '000000200001010015' };
  let outgoing: typeof input | undefined;
  const call = withTemporary(input, async (value) => {
    outgoing = value;
    expect(value.temporaryNumber).toBe('000000200001010015');
    if (!ok) throw new Error('conflict');
    return 'done';
  });
  expect(input.temporaryNumber).toBe('');
  await (ok
    ? expect(call).resolves.toBe('done')
    : expect(call).rejects.toThrow('conflict'));
  expect(outgoing?.temporaryNumber).toBe('');
});

// 两个原档都核对退回清单的岗位记录，不能漏掉已结束的账号。
// 已结束的绑定和工作原归属。
const items = [
  {
    category: 'BINDING',
    reference: 'old',
    original: 'P1',
    recipient: 'P2',
    staffNumber: '0009',
    name: '原登录账号',
  },
  {
    category: 'SEGMENT',
    reference: 'history',
    original: 'P1',
    recipient: 'P2',
    staffNumber: '0009',
    name: '示例乙店 · 收银',
  },
];

it('拆回时还须逐条核实已解除的绑定、任职段和任职原主', () => {
  const rows = originalRows({
    ...pair,
    items,
    kind: 'SPLIT',
    fromNumber: 'P1',
    toNumber: 'P2',
  });
  expect(rows).toHaveLength(5);
  expect(rows[4]).toMatchObject({
    side: 'TO',
    staff: '0009',
    label: '示例乙店 · 收银',
  });
});

// 核对清单拒绝不同的在用卡，不能根据客户端卡号自行判断。
it('只有后台授权返回的在用卡冲突才提示先换卡', async () => {
  const { pairIssue } = await import('../pair');
  const reason = 'PER_RECORD_CARD_MISMATCH';
  expect(pairIssue(409, { reason }, true)).toBe('cards');
  expect(pairIssue(403, { reason }, false)).toBe('transfer');
  expect(pairIssue(409, {}, true)).toBe('expired');
});

// 撤销清单的合成任职段。
const segment = {
  category: 'SEGMENT',
  reference: 'part',
  name: '示例甲店',
  original: 'P1',
  recipient: 'P2',
  staffNumber: '0007',
};

// 撤销时从当前根退回合并前的原档，工号按清单展示。
it('撤销归回清单接收方，来源不符时不能提交', () => {
  const item = segment;
  const base = { ...pair, kind: 'SPLIT', fromNumber: 'P1', toNumber: 'P2' };
  expect(originalRows({ ...base, items: [item] }).at(-1)).toMatchObject({
    side: 'TO',
    staff: '0007',
  });
  const unknown = originalRows({
    ...base,
    items: [{ ...item, original: 'P3' }],
  });
  const assigned = Object.fromEntries(
    unknown.map((row) => [row.key, row.side]),
  );
  expect(ownerProblem(unknown, assigned)).toEqual({ missing: true });
});

// 撤销时只核一次退回原档的工作、账号，分项按原始引用关联。
it('按拆回原档的工作和账号引用去重，不错配合并后的现根', () => {
  const archive = {
    jobs: [{ ...job, reference: 'part' }],
    activeBindings: ['user'],
  };
  const work = { ...segment, category: 'EMPLOYMENT' };
  const account = { ...segment, category: 'BINDING', reference: 'user' };
  const rows = originalRows({
    kind: 'SPLIT',
    fromNumber: 'P1',
    toNumber: 'P2',
    fromArchive: { jobs: [{ staffNumber: '0001' }] },
    toArchive: archive,
    items: [work, account, segment],
  });
  expect(rows).toHaveLength(4);
  expect(rows.map((row) => row.side)).toEqual(['FROM', 'TO', 'TO', 'TO']);
  expect(rows.at(-1)?.staff).toBe('0007');
});

// 用卡结论只用于说明，不能混进逐条归属核对。
it('换过卡再拆开时按两边工号给出用卡结论，不列入归属', () => {
  const card = { category: 'CARD', reference: 'NEW', recipient: 'P1' };
  const base = { ...pair, kind: 'SPLIT', fromNumber: 'P1', toNumber: 'P2' };
  const changed = {
    ...base,
    items: [card, { ...card, reference: 'ORIGINAL', recipient: 'P2' }],
  };
  expect(cardResults(changed)).toEqual([
    { staff: '0007', card: 'NEW' },
    { staff: '0008', card: 'ORIGINAL' },
  ]);
  expect(originalRows(changed)).toHaveLength(originalRows(base).length);
  expect(cardResults(base)).toEqual([]);
});
