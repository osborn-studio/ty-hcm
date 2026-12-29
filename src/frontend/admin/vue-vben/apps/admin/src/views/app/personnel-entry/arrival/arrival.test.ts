// 图18 只按到岗投影和服务端动作办理。
import { expect, it, vi } from 'vitest';

import { choices, identity, photoAccess } from './arrival';

// 虚构的获权待到岗行。
const row = {
  caseId: '91',
  effectiveOn: '2026-12-23',
  progress: '待到岗',
  actions: ['ARRIVED', 'ACTUAL_DATE', 'MISMATCH', 'NO_SHOW', 'CHANGE_PLAN'],
};
const data = {
  stage: 'ARRIVAL',
  mode: 'SELF',
  confirmation: '本人未确认',
  originals: [
    { category: 'ID_FRONT', assetId: '1', edition: '2', sequence: 1 },
  ],
};
const detail = { executionState: 'READY', state: 'NONE' };
const input = { day: row.effectiveOn, matched: true, today: '2026-12-24' };

// 日期只来自服务端，计划日前可登记提前到店，禁止按原日完成。
it('未到日期不能确认，日期不同只能按实改期', () => {
  const early = { ...input, today: '2026-12-22' };
  expect(choices(row, data, detail, early).arrive).toBe(false);
  const result = choices(row, data, detail, { ...early, day: early.today });
  expect(result).toMatchObject({ arrive: false, change: true });
  expect(choices(row, data, detail, input).arrive).toBe(true);
  expect(choices(row, data, detail, { ...input, matched: false }).arrive).toBe(
    false,
  );
});

// 实到、已亲验或待核消息均不容许直接取消。
it.each(['REPORTED', 'INSPECTED', 'MESSAGE'])('%s 不能确认未入职', (state) => {
  expect(choices(row, data, { ...detail, state }, input).absent).toBe(false);
  expect(choices(row, data, detail, input).absent).toBe(true);
});

// 本人认可与已完成见证均必须以服务端结论为准。
it.each(['本人未确认', '本人说有误', '本人已确认', '已当面核对'])(
  '代录%s',
  (confirmation) => {
    const view = { ...data, mode: 'PROXY', confirmation };
    const passed = ['已当面核对', '本人已确认'].includes(confirmation);
    expect(choices(row, view, detail, input).arrive).toBe(passed);
    const early = { ...input, day: '2026-12-22' };
    expect(choices(row, view, detail, early).change).toBe(passed);
  },
);

// 混入非本次所需的字段也不向页面提供。
it('仅保留查验字段和证件原件，照录号码前导零', () => {
  const view = identity({
    ...data,
    proxyReason: '隐私',
    arrangement: { salary: '私密' },
    values: {
      name: '虚构甲',
      'identity.number': '0001',
      'bank.number': '私密',
    },
    originals: [
      ...data.originals,
      { assetId: '2', edition: '2', sequence: 1, category: 'BANK_CARD' },
    ],
  });
  expect(view.number).toBe('0001');
  expect(JSON.stringify(view)).not.toMatch(/私密|隐私|BANK_CARD/);
  expect(view.photos).toHaveLength(1);
});

// 未确认的代录单也能据实登记来店和对不上，不能确认到岗。
it('只允许报到和异议时提供报到日期，不展示已到岗', () => {
  const state = { ...detail, actions: ['REPORT', 'MISMATCH'] };
  expect(choices(row, data, state, input)).toMatchObject({
    actual: true,
    mismatch: true,
    arrive: false,
    change: false,
  });
});

// 经办只改计划，不能取得亲验入口。
it('只有改计划动作时不填实际日期', () => {
  const owner = { ...row, actions: ['CHANGE_PLAN'] };
  expect(choices(owner, data, detail, input)).toMatchObject({
    actual: false,
    arrive: false,
    absent: false,
    change: false,
  });
});

// 离开查验阶段后旧回调与迟到原件都失效。
it('离开待到岗后令照片失效', async () => {
  let valid = true;
  const read = vi.fn(async () => ({ readKey: '一次查看' }));
  const shown = vi.fn();
  const file = photoAccess(() => valid, read, shown);
  const pending = file.read();
  valid = false;
  await expect(pending).rejects.toThrow();
  await expect(file.read()).rejects.toThrow();
  await expect(file.shown('原凭据')).rejects.toThrow();
  expect(read).toHaveBeenCalledOnce();
  expect(shown).not.toHaveBeenCalled();
  const state = { ...detail, executionState: 'CHECKING' };
  expect(choices(row, data, state, input).inspect).toBe(false);
});
