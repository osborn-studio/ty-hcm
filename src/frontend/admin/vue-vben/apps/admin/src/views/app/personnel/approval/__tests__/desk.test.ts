// 只用合成单据覆盖工作台和审批边界。
import { expect, it, vi } from 'vitest';

import {
  change,
  commands,
  deskPage,
  deskQuery,
  entryFields,
  entryPhotos,
  readDesk,
} from '../desk';

// 各菜单独立分页，按输入日期传递。
it('筛选与后续页保留原工号和快照', () => {
  const filters = {
    keyword: ' 0012 ',
    dates: ['2026-01-01', '2026-01-31'],
    storeId: '007',
  };
  expect(
    deskQuery('handled', filters, { page: 2, pageSize: 20 }, 's'),
  ).toMatchObject({
    tab: 'handled',
    keyword: '0012',
    storeId: '007',
    from: '2026-01-01',
    to: '2026-01-31',
    page: 2,
    pageSize: 20,
    snapshot: 's',
  });
  expect(
    deskQuery('pending', {}, { page: 1, pageSize: 20 }, 's').snapshot,
  ).toBeUndefined();
});

// 拒绝跨域混排，过期结果不能恢复已清空的表格。
it('我已办理撤权后丢弃晚到内容', async () => {
  const page = deskPage();
  const loading = page.read(async () => ({
    items: [{ business: 'PER', employeeName: '合成员工' }],
    total: '1',
  }));
  page.clear();
  expect(await loading).toEqual({ items: [], total: 0 });
  expect(page.snapshot).toBeUndefined();
});

// 人事列表不能混入组织待办。
it('组织单不进入人事工作台', async () => {
  const page = deskPage();
  const items = [{ business: 'PER', caseId: '01' }, { caseId: '02' }];
  const api = {
    PersonnelApprovalDesk: vi.fn().mockResolvedValue({ items, total: '21' }),
    WorkDesk: vi.fn().mockResolvedValue({ items: [{ business: 'ORG' }] }),
  };
  const query = deskQuery('pending', {}, { page: 1, pageSize: 20 });
  const value = await page.read(() => readDesk(api, query));
  expect(api.PersonnelApprovalDesk).toHaveBeenCalledWith(query);
  expect(api.WorkDesk).not.toHaveBeenCalled();
  expect(value.items).toEqual(items);
  expect(value.total).toBe(21);
});

// 后端回避和撤权时，界面和直接调用均不能批准。
it('经办或当事人没有获准动作，且后端拒绝仍向上抛出', async () => {
  const row = {
    caseId: '01',
    actions: ['RETURN'],
    revision: 2,
    version: '003',
    generation: 4,
  };
  const api = {
    PreviewPersonnelApproval: vi.fn().mockRejectedValue({ code: 403 }),
    ChangePersonnelApproval: vi.fn(),
  };
  expect(commands('pending', row, true)).toEqual(['RETURN']);
  expect(commands('handled', { actions: ['APPROVE'] }, true)).toEqual([]);
  await expect(
    change(api, row, { action: 'APPROVE', requestId: 'a' }),
  ).rejects.toMatchObject({ code: 403 });
  expect(api.PreviewPersonnelApproval).not.toHaveBeenCalled();
  await expect(
    change(
      api,
      { ...row, actions: ['APPROVE'] },
      { action: 'APPROVE', requestId: 'b' },
    ),
  ).rejects.toMatchObject({ code: 403 });
  expect(api.ChangePersonnelApproval).not.toHaveBeenCalled();
});

// 展示回执缺失或失败均不能通过。
it('只认可当前定位的身份证，两个回执都成功才能同意', async () => {
  const ack = vi
    .fn()
    .mockRejectedValueOnce({ code: 409 })
    .mockResolvedValue({});
  const photos = entryPhotos(
    [
      { category: 'ID_FRONT', assetId: '08', edition: '2' },
      { category: 'ID_BACK', assetId: '09', edition: '1' },
      { category: 'BANK', assetId: '03', edition: '1' },
    ],
    ack,
  );
  expect(photos.files).toHaveLength(2);
  const [first, second] = photos.files;
  if (!first || !second) throw new Error('两面定位缺失');
  expect(photos.ready()).toBe(false);
  await expect(first.shown('r')).rejects.toEqual({ code: 409 });
  await second.shown('s');
  expect(photos.ready()).toBe(false);
  await first.shown('t');
  expect(ack).toHaveBeenLastCalledWith({
    assetId: '08',
    edition: '2',
    readKey: 't',
  });
  expect(photos.ready()).toBe(true);
});

// 不回显任何卡片数据，姓名和手机仅取独立核验列。
it('无照片权限不放行，银行卡仅留核验状态', () => {
  const photos = entryPhotos([{ category: 'ID_FRONT', edition: '1' }], vi.fn());
  expect(photos.files).toHaveLength(0);
  expect(commands('pending', { actions: ['APPROVE'] }, photos.ready())).toEqual(
    [],
  );
  const rows = entryFields({
    employeeName: '合成甲',
    phone: '000',
    values: { bank: '合成行', name: '禁用' },
    bankVerification: 'PASSED',
  });
  expect(rows).toMatchObject({
    employeeName: '合成甲',
    phone: '000',
    bankVerified: true,
  });
  expect(JSON.stringify(rows)).not.toMatch(/合成行|禁用/);
});

// 后到提交按服务端冲突处理，不能自动覆盖新版本。
it('另一人先处理后只尝试一次，不能保存意见', async () => {
  const api = {
    PreviewPersonnelApproval: vi.fn().mockResolvedValue({ proof: 'p' }),
    ChangePersonnelApproval: vi.fn().mockRejectedValue({ code: 409 }),
  };
  const row = {
    caseId: '09',
    version: '002',
    revision: 3,
    generation: 1,
    actions: ['RETURN'],
  };
  await expect(
    change(api, row, { action: 'RETURN', requestId: 'a', reason: '核实' }),
  ).rejects.toMatchObject({ code: 409 });
  expect(api.PreviewPersonnelApproval.mock.calls[0]?.[0]).not.toHaveProperty(
    'requestId',
  );
  expect(api.ChangePersonnelApproval).toHaveBeenCalledTimes(1);
  expect(api.ChangePersonnelApproval).toHaveBeenCalledWith({
    caseId: '09',
    expectedVersion: '002',
    revisionNo: '3',
    generation: 1,
    action: 'RETURN',
    reason: '核实',
    proof: 'p',
    requestId: 'a',
  });
});

// 图 24 审批专用读数不复用本人填写或经办核验的原始值。
it('入职审批展示独立授权的证件类型和号码，原始填写项为空', () => {
  const fields = entryFields({
    identityKind: 'CN_ID',
    identityNumber: '000012345',
    confirmation: '本人已提交',
    values: {},
  });
  expect(fields).toMatchObject({
    documentNo: '000012345',
    documentType: 'CN_ID',
    confirmation: '本人已提交',
  });
  // 撤去审批专用字段后不从其他用途补值。
  const hidden = entryFields({
    values: { 'identity.number': '不显示', 'identity.kind': 'PASSPORT' },
  });
  expect(hidden.documentNo).toBeUndefined();
  expect(hidden.documentType).toBeUndefined();
});

// 合并审批通过后，只有持有该单执行动作的人才能在本人已办确认。
const approvedPair = {
  kind: 'RESOLUTION',
  caseId: '09',
  revision: 3,
  version: '003',
  generation: 0,
  actions: ['DISPATCH'],
  execution: 'READY',
  executionVersion: '0004',
};
it('已办只为具备执行资格的合拆单显示确认', () => {
  expect(commands('handled', approvedPair, false)).toEqual(['DISPATCH']);
  expect(commands('handled', { ...approvedPair, actions: [] }, true)).toEqual(
    [],
  );
  expect(commands('handled', { ...approvedPair, kind: 'ENTRY' }, true)).toEqual(
    [],
  );
  expect(
    commands('handled', { ...approvedPair, executionVersion: undefined }, true),
  ).toEqual([]);
  expect(commands('pending', approvedPair, true)).toEqual([]);
});

// 确认带回原修订和执行版本，不得用审批版本替代。
it('确认合并必须预览原件和执行版本', async () => {
  const api = {
    PreviewPersonnelApproval: vi.fn().mockResolvedValue({ proof: 'p' }),
    ChangePersonnelApproval: vi
      .fn()
      .mockResolvedValue({ execution: 'APPLIED' }),
  };
  await change(api, approvedPair, { action: 'DISPATCH', requestId: 'request' });
  const data = {
    action: 'DISPATCH',
    caseId: '09',
    revisionNo: '3',
    expectedVersion: '003',
    executionVersion: '0004',
  };
  expect(api.PreviewPersonnelApproval).toHaveBeenCalledWith(data);
  expect(api.ChangePersonnelApproval).toHaveBeenCalledWith({
    ...data,
    proof: 'p',
    requestId: 'request',
  });
});

// 拆回沿用同样的独立资格和执行版本要求。
it('撤销误合并只有本人已办的获权原单可确认生效', () => {
  const row = { ...approvedPair, kind: 'SPLIT' };
  expect(commands('handled', row, false)).toEqual(['DISPATCH']);
  expect(commands('handled', { ...row, actions: [] }, false)).toEqual([]);
  expect(
    commands('handled', { ...row, executionVersion: undefined }, false),
  ).toEqual([]);
});
