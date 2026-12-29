// 只用合成文件验证传输和回查，不在测试输出中包含员工内容。
import { expect, it, vi } from 'vitest';

import { createBatch, intakeOptions } from './transfer';
import { workbook } from './workbook';

const scope = { objectId: '001', templateKey: '签认', kind: 'ENTRY' };
const row = { row: 3, key: '合成', state: 'ELIGIBLE' };

// 表头和首块固定来自同一份文件，原文件名不出本地。
it('分块传输中断续传使用原请求、摘要、序号和首次截止时间', async () => {
  const api = endpoint();
  const batch = createBatch(api, scope);
  api.PartIntake.mockRejectedValueOnce(new Error('网络中断'));
  const file = sheet();
  await expect(batch.upload(file)).rejects.toThrow();
  await batch.upload(file);
  expect(api.BeginIntake).toHaveBeenCalledTimes(1);
  const parts = api.PartIntake.mock.calls.map(([part]) => part);
  expect(parts[0]).toEqual(parts[1]);
  expect(parts.map((p) => p.ordinal)).toEqual([1, 1, 2]);
  expect(parts[2].requestId).toBe(api.BeginIntake.mock.calls[0]?.[0].requestId);
  expect(batch.state.deadline).toBe('2099-01-02T01:23:00Z');
  expect(JSON.stringify(api.BeginIntake.mock.calls)).not.toContain(
    '合成原文件',
  );
});

// 结果未知不能切回确认；预检还未查清也不重新发送。
it('同名核实重新预检，确认断网后只查原批次', async () => {
  const api = endpoint();
  const batch = createBatch(api, scope);
  await batch.upload(sheet());
  await batch.verify('0009');
  api.ConfirmIntake.mockRejectedValueOnce(new Error('网络中断'));
  await expect(batch.submit()).rejects.toThrow();
  expect(api.ConfirmIntake.mock.calls[0]?.[0]).toMatchObject({
    verifiedNewRegistrations: ['0009'],
    keys: ['合成'],
  });
  await batch.submit();
  expect(batch.state.unknown).toBe(true);
  api.PreviewIntake.mockResolvedValue({
    lines: [{ ...row, state: 'ACCEPTED' }],
  });
  await batch.submit();
  expect(api.ConfirmIntake).toHaveBeenCalledTimes(1);
  expect(batch.state.unknown).toBe(false);
});

// 重复核实不重排此前已通过的登记。
it('多人核实沿用首次确认的顺序并去重', async () => {
  const api = endpoint();
  const batch = createBatch(api, scope);
  await batch.upload(sheet());
  await batch.verify('0009');
  await batch.verify('0002');
  await batch.verify('0002');
  expect(api.PreviewIntake).toHaveBeenLastCalledWith(
    expect.objectContaining({ verifiedNewRegistrations: ['0009', '0002'] }),
  );
});

// 恢复批次不能跨模板借用门店。
it('只用已签认模板并按用途选择，过期快照不可确认', async () => {
  const api = endpoint();
  const { options } = await intakeOptions(api, 'ENTRY');
  expect(options).toEqual([scope]);
  expect(api.TemplateIntake).toHaveBeenCalledWith({ optionsOnly: true });
  const batch = createBatch(api, scope, {
    requestId: '旧',
    deadline: '2001-01-01T00:00:00Z',
  });
  await expect(batch.submit()).rejects.toMatchObject({ code: 409 });
  expect(api.ConfirmIntake).not.toHaveBeenCalled();
});

// 只接收限定容量的工作簿，禁用 CSV。
it('拒绝伪装和过大文件，整本编码无截断', async () => {
  await expect(workbook(new File(['PK'], '表.csv'))).rejects.toMatchObject({
    code: 400,
  });
  await expect(workbook(new File(['坏表'], '表.xlsx'))).rejects.toMatchObject({
    code: 400,
  });
  await expect(workbook({ size: 20_971_521 } as File)).rejects.toMatchObject({
    code: 413,
  });
  expect(atob(await workbook(sheet()))).toHaveLength(40_964);
});

// 固定头与跨块末尾。
function sheet() {
  return new File(
    [new Uint8Array([80, 75, 3, 4]), new Uint8Array(40_960)],
    '合成原文件.xlsx',
  );
}

// 合成接口只返回当前登记的去向。
function endpoint() {
  return {
    TemplateIntake: vi
      .fn()
      .mockResolvedValue({ options: [scope, { ...scope, kind: 'HISTORY' }] }),
    BeginIntake: vi
      .fn()
      .mockResolvedValue({ deadline: '2099-01-02T01:23:00Z' }),
    PartIntake: vi.fn().mockResolvedValue({ state: 'RECEIVED' }),
    PreviewIntake: vi.fn().mockResolvedValue({ snapshot: '新', lines: [row] }),
    ConfirmIntake: vi.fn(),
  };
}

// 预检断网时已上传完毕，不应重新申报文件。
it('预检失败后继续只查原文件，部分失败不误报全部成功', async () => {
  const api = endpoint();
  const task = createBatch(api, scope);
  const file = sheet();
  api.PreviewIntake.mockRejectedValueOnce({ code: 503 });
  await expect(task.upload(file)).rejects.toMatchObject({ code: 503 });
  await task.upload(file);
  expect(api.BeginIntake).toHaveBeenCalledTimes(1);
  api.ConfirmIntake.mockResolvedValue({
    lines: [{ key: '合成', state: 'FAILED' }],
  });
  await task.submit();
  expect(task.state.confirmed).toBe(0);
  expect(task.state.unknown).toBe(false);
  expect(task.state.result?.lines?.[0]?.state).toBe('FAILED');
  expect(task.state.result?.snapshot).toBeUndefined();
});

// 首次确认发单即返回待填写及原单号，重新预检才使用已受理状态。
it('确认回执中的待填写入职单计入成功，缺原单号时只查不重发', async () => {
  const api = endpoint();
  const task = createBatch(api, scope);
  await task.upload(sheet());
  api.ConfirmIntake.mockResolvedValue({
    lines: [{ key: row.key, state: 'FILL', caseId: '0003' }],
  });
  await task.submit();
  expect(task.state.confirmed).toBe(1);
  expect(task.state.unknown).toBe(false);
  // 只有已确认的原组键和明确单号能证明已发单。
  const other = createBatch(api, scope);
  await other.upload(sheet());
  api.ConfirmIntake.mockResolvedValue({
    lines: [{ key: row.key, state: 'FILL' }],
  });
  await other.submit();
  expect(other.state.confirmed).toBe(0);
  expect(other.state.unknown).toBe(true);
});
