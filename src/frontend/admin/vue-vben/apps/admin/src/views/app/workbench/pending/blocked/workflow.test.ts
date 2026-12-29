// 按当前单据和代次验证处置，所有测试均用合成数据。
import type { Ticket } from '../../../personnel/approval/desk';

import { beforeEach, expect, it, vi } from 'vitest';

import { candidates, loadDetail, resolution } from './workflow';

// 使用共用的并发锁、请求号和错误分类。
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/api', async () => ({
  ...(await import('../../../../../api/composables/personnel-command')),
  ...(await import('../../../../../api/composables/personnel')),
  ...(await import('../../../../../api/composables/personnel-groups')),
}));

const api = {
  ListReassignmentCandidates: vi.fn(), // 重查人选
  ReadPersonnelPageCompare: vi.fn(), // 读取详情
  PreviewPersonnelApproval: vi.fn(), // 预览和查询
  ChangePersonnelApproval: vi.fn(), // 只提交一次
};
const row: Ticket = {
  caseId: '9007199254740997', // 原单
  revision: 3, // 修订
  version: '0002', // 本单版本
  generation: 5, // 当前任务
  executionVersion: '007', // 指令版本
  state: 'APPROVED', // 审批已通过
  execution: 'BLOCKED', // 执行已受阻
  actions: ['RESTORE'], // 当前可恢复
  kind: 'ENTRY', // 入职
};
const target = { caseId: row.caseId, revisionNo: '3', expectedVersion: '0002' };

// 每次办理取最新预览。
beforeEach(() => {
  vi.resetAllMocks();
  api.PreviewPersonnelApproval.mockResolvedValue({ proof: '合成预览' });
  api.ChangePersonnelApproval.mockResolvedValue({
    caseId: row.caseId,
    execution: 'READY',
  });
});

// 处置面板可办项仅采用本次处置详情的独立复核。
it('详情可补查实终止，收回的继续办理不再出现', async () => {
  api.ReadPersonnelPageCompare.mockResolvedValue({
    comparison: {
      actions: ['TERMINATE'],
      generation: 5,
      after: { company: '合成公司', 'identity.number': '禁显' },
    },
  });
  const detail = await loadDetail(api, row);
  expect(api.ReadPersonnelPageCompare).toHaveBeenCalledWith({
    ...target,
    blocked: true,
  });
  expect(detail.ticket.actions).toEqual(['TERMINATE']);
  expect(detail.fields.company).toBe('合成公司');
  expect(JSON.stringify(detail.fields)).not.toContain('禁显');
});

// 审批人名单分页仅列本步合格人员。
it('查询下一页带快照且不回显无权候选', async () => {
  api.ListReassignmentCandidates.mockResolvedValue({
    items: [
      { name: '合成甲', canApprove: true },
      { name: '合成乙', canApprove: false },
    ],
    total: '21',
    snapshot: '甲',
  });
  const result = await candidates(api, row, 2, '甲');
  expect(api.ListReassignmentCandidates).toHaveBeenCalledWith({
    ...target,
    generation: 5,
    page: 2,
    pageSize: 20,
    snapshot: '甲',
  });
  expect(result.people.map((p) => p.name)).toEqual(['合成甲']);
  expect(result.pool).toBe('some');
});

// 所有动作先校验，不凭旧列表和候选人推断处置权。
it('回避、缺依据、改主意、未明均未发出预览', async () => {
  const submit = resolution(api, { ...row, actions: ['TERMINATE'] });
  await expect(submit({ action: 'RESTORE' })).rejects.toMatchObject({
    code: 403,
  });
  await expect(
    submit({ action: 'TERMINATE', reason: '岗位撤销' }),
  ).rejects.toMatchObject({ code: 400 });
  await expect(
    submit({ action: 'TERMINATE', reason: '不想办了', evidence: '核实' }),
  ).rejects.toMatchObject({ code: 400 });
  expect(api.PreviewPersonnelApproval).not.toHaveBeenCalled();
});

// 执行版本与审批版本不能混淆。
it('继续办理预览和提交使用同一执行版本，连点不重办', async () => {
  const send = resolution(api, row);
  await Promise.all([send({ action: 'RESTORE' }), send({ action: 'RESTORE' })]);
  const request = {
    ...target,
    generation: 5,
    executionVersion: '007',
    action: 'RESTORE',
  };
  expect(api.PreviewPersonnelApproval).toHaveBeenCalledWith(request);
  expect(api.ChangePersonnelApproval).toHaveBeenCalledTimes(1);
  expect(api.ChangePersonnelApproval).toHaveBeenCalledWith({
    ...request,
    proof: '合成预览',
    requestId: expect.any(String),
  });
});

// 换人不传成员或执行版本，实际分派由后端重验。
it('换人仅传原因，确定失败后同内容重试沿用原号', async () => {
  const ticket = { ...row, actions: ['REASSIGN'], state: 'BLOCKED' };
  const send = resolution(api, ticket, 'some');
  api.ChangePersonnelApproval.mockRejectedValueOnce({ code: 429 });
  const input = { action: 'REASSIGN' as const, reason: ' 原审批人离职 ' };
  await expect(send(input)).rejects.toMatchObject({ code: 429 });
  await send(input);
  const calls = api.ChangePersonnelApproval.mock.calls;
  expect(calls[0]?.[0]).toEqual({
    ...target,
    action: 'REASSIGN',
    reason: '原审批人离职',
    generation: 5,
    proof: '合成预览',
    requestId: calls[1]?.[0].requestId,
  });
});

// 服务端未给证明时不发写入。
it('预览失效提示冲突，重读前不提交', async () => {
  api.PreviewPersonnelApproval.mockResolvedValue({});
  await expect(
    resolution(api, row)({ action: 'RESTORE' }),
  ).rejects.toMatchObject({ code: 409 });
  expect(api.ChangePersonnelApproval).not.toHaveBeenCalled();
});

// 仅模拟原单当前结果。
function receipt(resultAction: string) {
  api.PreviewPersonnelApproval.mockResolvedValueOnce({
    caseId: row.caseId,
    resultAction,
  });
}

// 只认原动作和原单的回执。
it('结果未明只按原号查，其他动作的结果不能当成功', async () => {
  const send = resolution(api, row);
  api.ChangePersonnelApproval.mockRejectedValueOnce({ code: 503 });
  const input = { action: 'RESTORE' as const };
  await expect(send(input)).rejects.toMatchObject({ code: 503 });
  receipt('TERMINATE');
  await expect(send(input)).rejects.toMatchObject({ code: 503 });
  receipt('RESTORE');
  await expect(send(input)).resolves.toMatchObject({ resultAction: 'RESTORE' });
  expect(api.PreviewPersonnelApproval).toHaveBeenLastCalledWith({
    caseId: row.caseId,
    action: 'RESTORE',
    requestId: api.ChangePersonnelApproval.mock.calls[0]?.[0].requestId,
    resultOnly: true,
  });
  expect(api.ChangePersonnelApproval).toHaveBeenCalledTimes(1);
});

// 预览只读，网络失败后重新预览，不能去查从未发出的办理命令。
it('预览断线保留输入，重试后只写一次', async () => {
  const send = resolution(api, row);
  api.PreviewPersonnelApproval.mockRejectedValueOnce({ code: 503 });
  await expect(send({ action: 'RESTORE' })).rejects.toMatchObject({
    preview: true,
  });
  await send({ action: 'RESTORE' });
  expect(api.PreviewPersonnelApproval.mock.calls[1]?.[0]).toMatchObject({
    action: 'RESTORE',
    executionVersion: '007',
  });
  expect(api.ChangePersonnelApproval).toHaveBeenCalledTimes(1);
});

// 受理不等于办成。仍有阻碍或结果未明时不能宣告生效。
it('继续后只按执行回执区分仍受阻、待核和恢复原步骤', async () => {
  const { outcome } = await import('./workflow');
  expect(outcome('RESTORE', { execution: 'BLOCKED' })).toBe('stillBlocked');
  expect(outcome('RESTORE', { execution: 'CHECKING' })).toBe('checking');
  expect(outcome('RESTORE', { execution: 'READY' })).toBe('restored');
  expect(outcome('TERMINATE', { execution: 'BLOCKED' })).toBe('checking');
  expect(outcome('TERMINATE', { execution: 'TERMINATED' })).toBe('terminated');
  expect(outcome('EXCEPTION_RETURN', { state: 'RETURNED' })).toBe('terminated');
});

// 详情撤掉的列不能用先前列表补回。
it('单据详情只显示本次授权，人员和岗位取新的回读', async () => {
  api.ReadPersonnelPageCompare.mockResolvedValue({
    name: '合成乙',
    staffNo: '0009',
    position: '新岗位',
    comparison: { after: {} },
  });
  const detail = await loadDetail(api, {
    ...row,
    employeeName: '旧姓名',
    storeName: '旧门店',
  });
  expect(detail.fields).toMatchObject({
    employeeName: '合成乙',
    staffNo: '0009',
    position: '新岗位',
  });
  expect(detail.fields.store).toBeUndefined();
  expect(detail.ticket.actions).toEqual([]);
});

// 四类核对是独立处置行，只查相应名单，不套用普通审批详情。
it.each(['NAME', 'CARD', 'OLD_STAFF', 'OPENING'])(
  '%s 查候选无人时仅按授权退回',
  async (kind) => {
    const ticket = { ...row, kind, actions: ['REVIEW_CANDIDATES'] };
    const action = `RETURN_${kind}`;
    api.ListReassignmentCandidates.mockResolvedValue({
      total: '0',
      actions: [action, 'TERMINATE'],
    });
    const detail = await loadDetail(api, ticket);
    expect(api.ReadPersonnelPageCompare).not.toHaveBeenCalled();
    const page = await candidates(api, ticket);
    expect(api.ListReassignmentCandidates).toHaveBeenCalledWith({
      ...target,
      action: kind,
      generation: 5,
      page: 1,
      pageSize: 20,
    });
    expect(detail.ticket.actions).toEqual([]);
    expect(page.actions).toEqual([action]);
  },
);

// 只放入一名合成的当前合格核对人。
function available(actions: string[]) {
  api.ListReassignmentCandidates.mockResolvedValue({
    total: '1',
    items: [{ name: '合成甲', canApprove: true }],
    actions,
  });
}

// 同名和换卡都按名单授权，不手工指定接手人。
it.each(['NAME', 'CARD'] as const)(
  '%s 有合格人重新分派，原因必填且不回传候选',
  async (kind) => {
    const action = `REASSIGN_${kind}` as const;
    const source = { ...row, kind, actions: ['REVIEW_CANDIDATES'] };
    available([action, `RETURN_${kind}`]);
    const page = await candidates(api, source);
    expect(page.actions).toEqual([action]);
    const ticket = { ...source, actions: page.actions };
    const send = resolution(api, ticket, page.pool);
    await expect(send({ action, reason: ' ' })).rejects.toMatchObject({
      code: 400,
    });
    await send({ action, reason: ' 需要独立复核 ' });
    expect(api.PreviewPersonnelApproval).toHaveBeenCalledWith({
      ...target,
      generation: 5,
      action,
      reason: '需要独立复核',
    });
  },
);

// 动态派发不允许在前端伪造重新分派或退回。
it.each(['OLD_STAFF', 'OPENING'])(
  '%s 有合格人自动核对，无需另发指令',
  async (kind) => {
    api.ListReassignmentCandidates.mockResolvedValue({
      items: [{ name: '合成乙', canApprove: true }],
      total: '1',
    });
    const page = await candidates(api, {
      ...row,
      kind,
      actions: ['REVIEW_CANDIDATES'],
    });
    expect(page.actions).toEqual([]);
    expect(api.ChangePersonnelApproval).not.toHaveBeenCalled();
  },
);
