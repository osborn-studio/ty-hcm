// 入职单上的各动作只使用列表当前版本和回执里的定位。
import { expect, it, vi } from 'vitest';

import {
  actionPayload,
  approveAction,
  arrangementValues,
  deletePayload,
  refillPayload,
  switchPayload,
} from './actions';

const row = {
  caseId: '90071992547409999',
  revisionNo: '002',
  version: '007',
  docketVersion: '011',
  generation: '3',
  executionVersion: '004',
};
const target = {
  caseId: row.caseId,
  revisionId: '001',
  version: '011',
  fillEpoch: '02',
};

// 取消必须有原因和确认，先预览再以同一正文和证明受理。
it('没有原因或未确认取消都不提交；确认后员工看到已取消回执', async () => {
  const preview = vi.fn().mockResolvedValue({ proof: '预览依据' });
  const commit = vi.fn().mockResolvedValue({ state: 'CANCELLED' });
  const input = { action: 'CANCEL', row, reason: '  岗位关闭  ' };
  await expect(
    approveAction({ ...input, reason: '  ' }, true, { preview, commit }),
  ).rejects.toThrow();
  await expect(
    approveAction(input, false, { preview, commit }),
  ).rejects.toThrow();
  expect(preview).not.toHaveBeenCalled();
  expect(commit).not.toHaveBeenCalled();
  expect(await approveAction(input, true, { preview, commit })).toMatchObject({
    state: 'CANCELLED',
  });
  const body = {
    caseId: row.caseId,
    action: 'CANCEL',
    reason: '岗位关闭',
    revisionNo: '002',
    expectedVersion: '007',
  };
  expect(preview).toHaveBeenCalledWith(body);
  expect(commit).toHaveBeenCalledWith({ ...body, proof: '预览依据' });
});

// 回执不是取消终态时不误报。
it('缺预览或未返回已取消不能按取消成功处理', async () => {
  const commit = vi.fn().mockResolvedValue({ state: 'PENDING' });
  const input = { action: 'CANCEL', row, reason: '岗位关闭' };
  await expect(
    approveAction(input, true, { preview: async () => ({}), commit }),
  ).rejects.toThrow();
  expect(commit).not.toHaveBeenCalled();
  await expect(
    approveAction(input, true, {
      preview: async () => ({ proof: '预览' }),
      commit,
    }),
  ).rejects.toThrow();
});

// 接手的目标由授权候选提供，撤回只带审批代次。
it('接手使用目标成员和原因，撤回不误送执行版', () => {
  expect(
    actionPayload({ action: 'TAKE_OVER', row, reason: '经办离职', member: 18 }),
  ).toEqual({
    action: 'TAKEOVER',
    caseId: row.caseId,
    revisionNo: '002',
    expectedVersion: '007',
    reason: '经办离职',
    takeoverMemberId: 18,
  });
  expect(() =>
    actionPayload({ action: 'TAKE_OVER', row, reason: '经办离职' }),
  ).toThrow();
  expect(actionPayload({ action: 'WITHDRAW', row })).toEqual({
    action: 'WITHDRAW',
    caseId: row.caseId,
    revisionNo: '002',
    expectedVersion: '007',
    generation: 3,
  });
});

// 草稿和已取消原单定位不可互换。
it('删除传原草稿定位和二次确认，重开使用结束版', () => {
  expect(() => deletePayload(row, true)).toThrow();
  const draft = { sourceKey: '000123', revisionId: '0003' };
  expect(() => deletePayload({ ...row, draftTarget: draft }, false)).toThrow();
  expect(deletePayload({ ...row, draftTarget: draft }, true)).toEqual({
    ...draft,
    confirm: true,
  });
  expect(refillPayload(row)).toEqual({ caseId: row.caseId, endVersion: '011' });
});

// 切换回本人不再携带代录说明。
it('改为代录必选原因，其他原因须补充说明', () => {
  expect(() => switchPayload(target, true, { proxyKind: 'OTHER' })).toThrow();
  expect(
    switchPayload(target, true, {
      proxyKind: 'OTHER',
      proxyDetail: '  现场办理 ',
    }),
  ).toEqual({
    target,
    proxy: true,
    reason: { kind: 'OTHER', detail: '现场办理' },
  });
  expect(switchPayload(target, false, {})).toEqual({ target, proxy: false });
});

// 详情重新填写时沿用业务键，不把显示名称当成键。
it('修改安排使用获权工资、编制与试用期，未给的工资不猜测', () => {
  const terms = {
    company: '甲',
    store: '001',
    date: '2027-01-02',
    relation: 'FULL',
    balance: 'COUNT',
    salary: '1100.01',
  };
  expect(arrangementValues(terms)).toMatchObject({
    company: '甲',
    store: '001',
    start: '2027-01-02',
    employment: 'FULL_TIME',
    seat: 'COUNT',
    amount: '1100.01',
    noProbation: true,
  });
  expect(arrangementValues({}).amount).toBeUndefined();
});

// 业务页只向对应子页面传单据和动作，不把证件内容放进路由。
it('核验、计划改期和查验分别进入各自的页面', async () => {
  const { companion } = await import('./companion');
  expect(companion('RETURN_FIELDS')).toBe('verify');
  expect(companion('CHANGE_PLAN')).toBe('reschedule');
  expect(companion('ARRIVED')).toBe('arrival');
  expect(companion('import')).toBe('intake');
  expect(companion('CANCEL')).toBeUndefined();
});

// 发现账号归属可疑时，先读最新办理回执，再由当前经办申请暂停。
it('暂停专号必须有办理说明和上一回执，不能借接手动作', async () => {
  const { pauseLogin } = await import('./actions');
  const current = { revisionId: '0001', version: '0999', receipt: '0003' };
  expect(pauseLogin(row, current, ' 归属待核 ')).toEqual({
    action: 'PAUSE',
    caseId: row.caseId,
    revisionId: '0001',
    version: '0999',
    previous: '0003',
    reason: '归属待核',
  });
  expect(() => pauseLogin(row, current, ' ')).toThrow();
  expect(() => pauseLogin(row, {}, '归属待核')).toThrow();
});

// 从核验返回时只允许本单三种办理动作，接手沿用行版本。
it('核验联动只使用当前入职单，接手动作转为列表动作', async () => {
  const { verificationAction } = await import('./companion');
  expect(verificationAction(row, 'TAKEOVER', row.caseId)).toEqual({
    row,
    action: 'TAKE_OVER',
  });
  for (const action of ['EDIT_JOB', 'EDIT_PROXY']) {
    expect(verificationAction(row, action, row.caseId)).toEqual({
      row,
      action,
    });
  }
  expect(verificationAction(row, 'TAKEOVER', '另一单')).toBeUndefined();
  expect(verificationAction(row, 'DELETE', row.caseId)).toBeUndefined();
});

// P87 删除只继承版本定位，不能回送空内容、更新掩码和旧请求号。
it('作废首稿只发送本次确认及原定位', () => {
  const source = {
    origin: 'PAGE',
    sourceKey: '编号',
    objectId: '一店',
    sourceVersion: '1',
    expectedVersion: '02',
    revisionId: '03',
    revisionNo: '1',
  };
  const draftTarget = {
    ...source,
    updateMask: '',
    clearNote: false,
    requestId: 'old',
    data: undefined,
  };
  expect(Object.keys(deletePayload({ draftTarget }, true)).sort()).toEqual(
    Object.keys({ ...source, confirm: true }).sort(),
  );
});
