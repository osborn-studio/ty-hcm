// 图41与44先预览再确认，独立取消和版本按原单执行。
import { expect, it, vi } from 'vitest';

import { actionBody, commit, prepare, save, voidBody } from './commands';

// 原号和版本保留文本。
const row = {
  caseId: '0001',
  revisionId: '21',
  revisionNo: '1',
  version: '9007199254740993',
  generation: '2',
  executionVersion: '4',
  actions: ['APPLY', 'REQUEST_CANCEL'],
};

// 只有第一人取消权时不允许发出第二人的确认。
it('提出取消和确认取消分别依赖后端返回的两人动作', () => {
  expect(
    actionBody({ row, action: 'REQUEST_CANCEL', reason: ' 计划调整 ' }),
  ).toMatchObject({
    action: 'CANCEL',
    reason: '计划调整',
    executionVersion: '4',
  });
  expect(() =>
    actionBody({ row, action: 'CONFIRM_CANCEL', reason: '同意' }),
  ).toThrow();
  const other = { ...row, actions: ['CONFIRM_CANCEL'] };
  expect(
    actionBody({ row: other, action: 'CONFIRM_CANCEL', reason: '核实' }),
  ).toMatchObject({ action: 'CONFIRM_CANCEL', reason: '核实' });
  expect(() =>
    actionBody({ row: other, action: 'REQUEST_CANCEL', reason: '同意' }),
  ).toThrow();
});

// 旧页签越权时，预览拒绝不能继续发确认。
it('同一自然人换账号仍须通过本次服务端身份复核', async () => {
  const preview = vi.fn().mockRejectedValue({ code: 403 });
  const confirm = vi.fn();
  const body = actionBody({
    row: { ...row, actions: ['CONFIRM_CANCEL'] },
    action: 'CONFIRM_CANCEL',
    reason: '复核',
  });
  await expect(
    prepare(body, preview).then((cmd) => commit(cmd, confirm)),
  ).rejects.toMatchObject({ code: 403 });
  expect(confirm).not.toHaveBeenCalled();
});

// 生效按修订、审批代次和执行版本一并确认。
it('二次确认用原单版本和预览依据，不按日期自动生效', async () => {
  const body = actionBody({ row, action: 'APPLY' });
  expect(body).toEqual({
    action: 'DISPATCH',
    caseId: '0001',
    revisionNo: '1',
    expectedVersion: row.version,
    generation: 2,
    executionVersion: '4',
  });
  const signed = await prepare(
    body,
    vi.fn().mockResolvedValue({ proof: 'verified' }),
  );
  const confirm = vi.fn().mockResolvedValue({ caseId: row.caseId });
  await commit(signed, confirm);
  expect(confirm).toHaveBeenCalledWith({ ...body, proof: 'verified' });
  await expect(prepare(body, vi.fn().mockResolvedValue({}))).rejects.toThrow();
});

// 草稿删除不能用于已送审单据。
it('只能删除明确允许且未提交过的第一稿', () => {
  const draft = {
    ...row,
    actions: ['DELETE'],
    generation: '0',
    progress: '待提交',
  };
  expect(voidBody(draft)).toEqual({
    caseId: '0001',
    revisionId: '21',
    revisionNo: '1',
    expectedVersion: row.version,
    confirm: true,
  });
  expect(() => voidBody({ ...draft, revisionNo: '2' })).toThrow();
  expect(() => voidBody(row)).toThrow();
});

// 接手只带当前服务端候选，撤回不带指令版本。
it('接手和撤回沿用实际办理依据', () => {
  const ticket = { ...row, actions: ['TAKE_OVER', 'WITHDRAW'] };
  expect(
    actionBody({ action: 'TAKE_OVER', row: ticket, member: 8, reason: '调离' }),
  ).toMatchObject({ takeoverMemberId: 8, action: 'TAKEOVER' });
  expect(actionBody({ action: 'WITHDRAW', row: ticket })).not.toHaveProperty(
    'executionVersion',
  );
});

// 同一次末日申请先预览，预览依据不一致时不得建单。
it('核对结束兼岗的原记录和末日后才保存', async () => {
  const data = { segmentNo: 's', employmentNo: 'e', lastDay: '2027-01-01' };
  const api = {
    PreviewPersonnelAssignmentEnd: vi
      .fn()
      .mockResolvedValueOnce({ ...data, lastDay: '2027-01-02' })
      .mockResolvedValue(data),
    CreatePersonnelAssignmentEnd: vi.fn(),
  };
  const request = { requestId: 'once', intent: { assignmentEnd: data } };
  await expect(save(request, api)).rejects.toThrow();
  expect(api.CreatePersonnelAssignmentEnd).not.toHaveBeenCalled();
  await save(request, api);
  expect(api.CreatePersonnelAssignmentEnd).toHaveBeenCalledWith({
    ...data,
    requestId: 'once',
  });
});

// 修改只替换原修订，工作版本与单据版本独立。
it('修改草稿不新开一张，内层同一次请求复用原号', async () => {
  const api = {
    SavePersonnelPageRevision: vi.fn(),
    CreatePersonnelMove: vi.fn(),
  };
  const move = { kind: 'PAY', expectedVersion: '7', amount: '123.45' };
  await save({ intent: { move }, row, requestId: 'same' }, api);
  expect(api.SavePersonnelPageRevision).toHaveBeenCalledWith(
    expect.objectContaining({
      caseId: row.caseId,
      revisionId: row.revisionId,
      expectedVersion: row.version,
      move: { ...move, requestId: 'same' },
    }),
  );
  expect(api.CreatePersonnelMove).not.toHaveBeenCalled();
});
