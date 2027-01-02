// 使用页面实际控制器核实草稿回读和账号冲突后输入保留。
import { beforeEach, expect, it, vi } from 'vitest';

import { useIssue } from './use-issue';

// 仅替换请求边界和提示，页面状态、回读与保存走实际实现。
const entry = vi.hoisted(() => ({
  CheckEntryLogin: vi.fn(),
  CreateEntryPageDraft: vi.fn(),
  SaveEntryPageDraft: vi.fn(),
  ReadEntryPageDraft: vi.fn(),
  ListEntryPosts: vi.fn(),
  IssuePersonnelEntry: vi.fn(),
}));
const verify = vi.hoisted(() => ({ ReadEntryVerification: vi.fn() }));
vi.mock('#/api', () => ({
  usePersonnel: () => ({ entry, verify }),
  personnelCommand: (send: unknown) => send,
  personnelFailure: (error: { code: number }) => error.code,
  personnelMessage: () => '',
  personnelPaging: () => ({ page: 1, pageSize: 20 }),
}));
vi.mock('ant-design-vue', () => ({ notification: { success: vi.fn() } }));
vi.mock('./presentation', () => ({ label: (key: string) => key }));

// 同一员工两次保存，旧稿定位带原始文本版本。
const terms = { company: '甲', store: '0001' };
const target = { expectedVersion: '0007', objectId: '0001' };
const props = {
  row: {},
  edit: false,
  directory: { allowed: ['name', 'login', 'company', 'store', 'mode', 'seat'] },
};
beforeEach(() => vi.clearAllMocks());

// 切换账号不抹掉其他字段。
it('登录名被占用提示更换，姓名、薪资和门店仍在', async () => {
  const editor = useIssue(props, vi.fn());
  editor.change({ ...terms, name: '小乔', login: 'example', amount: '135.60' });
  entry.CheckEntryLogin.mockResolvedValue({ state: 'TAKEN' });
  await editor.checkLogin();
  expect(editor.login.value).toBe('taken');
  expect(editor.values.value).toMatchObject({
    ...terms,
    name: '小乔',
    login: 'example',
    amount: '135.60',
  });
});

// 空项不阻拦保存，冲突先展示差异，不重投。
it('保留草稿直至明确选择，再使用新版定位保存', async () => {
  const editor = useIssue(props, vi.fn());
  editor.change({ company: '甲', name: '小乔' });
  editor.change({ store: '0001' });
  entry.CreateEntryPageDraft.mockResolvedValue({
    editable: props.directory.allowed,
    target,
    content: { name: '小乔', terms },
  });
  await editor.save(true);
  expect(entry.CreateEntryPageDraft).toHaveBeenCalledTimes(1);
  editor.change({ name: '小桥' });
  entry.SaveEntryPageDraft.mockRejectedValueOnce({ code: 409 });
  const latest = { ...target, expectedVersion: '0008' };
  entry.ReadEntryPageDraft.mockResolvedValue({
    editable: props.directory.allowed,
    target: latest,
    content: { name: '小荞', terms },
  });
  await editor.save(true);
  expect(editor.values.value.name).toBe('小桥');
  expect(editor.comparison.value).toContainEqual({
    label: 'name',
    before: '小荞',
    after: '小桥',
  });
  expect(entry.SaveEntryPageDraft).toHaveBeenCalledTimes(1);
  editor.resolve(true);
  entry.SaveEntryPageDraft.mockResolvedValue({
    editable: props.directory.allowed,
    target: latest,
    content: { name: '小桥', terms },
  });
  await editor.save(true);
  expect(entry.SaveEntryPageDraft).toHaveBeenLastCalledWith(
    expect.objectContaining({
      target: latest,
      content: expect.objectContaining({ name: '小桥' }),
    }),
  );
});

// 首次发单时无须登记号，只有核对成功且点击确认才执行发单。
it('无空缺仍可核对开通账号，确认后向员工发出整份安排', async () => {
  const done = vi.fn();
  const allowed = [
    ...props.directory.allowed,
    'position',
    'supervisor',
    'payGroup',
    'amount',
    'start',
    'employment',
    'noProbation',
  ];
  const editor = useIssue({ ...props, directory: { allowed } }, done);
  await editor.read();
  editor.change({ company: '甲', name: '小乔', login: 'example' });
  const post = {
    position: 'A',
    free: 0,
    supervisor: '0005',
    suggested: ['0005'],
  };
  entry.ListEntryPosts.mockResolvedValue({
    editable: allowed,
    items: [post],
    groups: [{ group: '月薪', unit: 'MONTH' }],
    total: 1,
  });
  editor.change({
    store: '0001',
    start: '2027-01-03',
    employment: 'FULL_TIME',
  });
  await vi.waitFor(() => expect(editor.posts.value).toHaveLength(1));
  editor.change({
    position: 'A',
    payGroup: '月薪',
    amount: '100.20',
    noProbation: true,
  });
  entry.CheckEntryLogin.mockResolvedValue({ state: 'NONE' });
  expect(await editor.prepare()).toBe(true);
  expect(entry.IssuePersonnelEntry).not.toHaveBeenCalled();
  entry.IssuePersonnelEntry.mockResolvedValue({
    caseId: '0006',
    state: 'FILL',
  });
  await editor.save(false);
  expect(entry.IssuePersonnelEntry).toHaveBeenCalledWith(
    expect.objectContaining({
      mode: 'SELF',
      name: '小乔',
      confirmed: true,
      terms: expect.objectContaining({
        supervisor: '0005',
        amount: '100.20',
        noProbation: true,
        seat: 'COUNT',
      }),
    }),
  );
  expect(done).toHaveBeenCalledTimes(1);
});

// 草稿保存失败后不得使用旧版本发起。
it('请求结果未知时不允许填入新的工资或改为另一个业务动作', async () => {
  const editor = useIssue(props, vi.fn());
  editor.change({ ...terms, name: '小乔' });
  entry.CreateEntryPageDraft.mockRejectedValueOnce({ code: 503 });
  await editor.save(true);
  expect(editor.checking.value).toBe(true);
  editor.change({ name: '小桥' });
  expect(editor.values.value.name).toBe('小乔');
  await editor.save(false);
  expect(entry.IssuePersonnelEntry).not.toHaveBeenCalled();
  expect(entry.CreateEntryPageDraft).toHaveBeenCalledTimes(1);
});

// 编辑安排有独立的授权读取，不能借只读详情填表。
it('改用工安排读取 EDIT_JOB，使用明确的编制和免试用值', async () => {
  const row = { caseId: '足够长的原单定位' };
  const editor = useIssue({ ...props, row, edit: true }, vi.fn());
  verify.ReadEntryVerification.mockResolvedValue({
    arrangement: {
      company: '甲',
      store: '0001',
      seat: 'EXEMPT',
      exemptReason: '劳务外包',
      relation: 'LABOR',
      noProbation: 'false',
    },
  });
  await editor.read();
  expect(verify.ReadEntryVerification).toHaveBeenCalledWith({
    ...row,
    purpose: 'EDIT_JOB',
  });
  expect(editor.values.value).toMatchObject({
    seat: 'EXEMPT',
    noProbation: false,
    company: '甲',
    store: '0001',
  });
  editor.change({ company: '乙' });
  expect(editor.values.value.company).toBe('甲');
});

// 批量导入可以不带上级，送审前要在这里补选，不能因为原来没有就不给这一项。
it('导入单没有上级时，改用工安排仍给出上级供选择', async () => {
  const row = { caseId: '导入单定位' };
  const editor = useIssue({ ...props, row, edit: true }, vi.fn());
  verify.ReadEntryVerification.mockResolvedValue({
    arrangement: { company: '甲', store: '0001', position: '岗' },
  });
  await editor.read();
  expect(editor.values.value.supervisor).toBeUndefined();
  expect(editor.allowed.value).toContain('supervisor');
});

// 已核登记只可在明确指定且再次核对一致时随单使用。
it('核对本人并明确选定原账号，发起只交本次获准的登记', async () => {
  const editor = useIssue(props, vi.fn());
  const identity = { ...terms, name: '小乔', login: 'example' };
  editor.change(identity);
  const registration = '90071992547409999';
  entry.CheckEntryLogin.mockResolvedValue({ state: 'EXISTING', registration });
  expect(await editor.checkLogin()).toBe(false);
  expect(entry.CheckEntryLogin).toHaveBeenCalledWith(identity);
  editor.selectAccount(true);
  expect(await editor.checkLogin()).toBe(true);
  await editor.save(false);
  expect(entry.IssuePersonnelEntry).toHaveBeenCalledWith(
    expect.objectContaining({ registration, name: '小乔', login: 'example' }),
  );
  editor.change({ name: '小肖' });
  expect(editor.selectedAccount.value).toBe(false);
  expect(await editor.checkLogin()).toBe(false);
});

// 已停用或未经证实的账号不能直接使用。
it.each(['DISABLED', 'EXISTING'])('缺少本人登记不能复用 %s', async (state) => {
  const editor = useIssue(props, vi.fn());
  editor.change({ ...terms, name: '小乔', login: 'example' });
  entry.CheckEntryLogin.mockResolvedValue({ state });
  expect(await editor.checkLogin()).toBe(false);
  editor.selectAccount(true);
  expect(editor.selectedAccount.value).toBe(false);
});

// 草稿登记号不能用预查的其他登记代替，新开账号也带本稿定位。
it.each(['NONE', 'EXISTING'])(
  '从草稿发起时核对和提交均沿用原登记 %s',
  async (state) => {
    const editor = useIssue(props, vi.fn());
    const identity = { login: 'example', name: '小乔' };
    const registration = '0000011';
    editor.change({ ...terms, ...identity });
    entry.CreateEntryPageDraft.mockResolvedValue({
      editable: props.directory.allowed,
      registration,
      target,
      content: { terms, ...identity },
    });
    await editor.save(true);
    entry.CheckEntryLogin.mockResolvedValue({ state });
    await editor.checkLogin();
    expect(entry.CheckEntryLogin).toHaveBeenCalledWith({
      ...terms,
      ...identity,
      registration,
    });
    if (state === 'EXISTING') editor.selectAccount(true);
    expect(await editor.checkLogin()).toBe(true);
    entry.IssuePersonnelEntry.mockResolvedValue({ caseId: '0006' });
    await editor.save(false);
    expect(entry.IssuePersonnelEntry).toHaveBeenCalledWith(
      expect.objectContaining({ registration, draft: target }),
    );
  },
);

// 缺少可办字段时不出现空白错误或越权字段名。
it('只获部分填写项时不提示未获准的字段，也不静默提交', async () => {
  const editor = useIssue(props, vi.fn());
  await editor.read();
  editor.change({ ...terms, login: 'example', name: '小乔' });
  expect(await editor.prepare()).toBe(false);
  expect(editor.errors.value).toEqual([]);
  expect(editor.notice.value?.message).toBe('editDenied');
  expect(entry.CheckEntryLogin).not.toHaveBeenCalled();
});

// 已展示机密项在另一位经办更新草稿并撤权后不再进入对照。
it('失去工资权限后保存和冲突对照均不包含原工资', async () => {
  const editor = useIssue(props, vi.fn());
  editor.change({ ...terms, amount: '1200.20' });
  entry.CreateEntryPageDraft.mockResolvedValue({
    editable: props.directory.allowed,
    target,
    content: { terms },
  });
  await editor.save(true);
  const saved = entry.CreateEntryPageDraft.mock.calls[0]?.[0].content.terms;
  expect(saved.amount).toBeUndefined();
  editor.change({ amount: '1200.20' });
  entry.SaveEntryPageDraft.mockRejectedValueOnce({ code: 409 });
  entry.ReadEntryPageDraft.mockResolvedValue({
    editable: props.directory.allowed,
    target,
    content: { terms },
  });
  await editor.save(true);
  expect(editor.comparison.value).toEqual([]);
});

// 草稿回读覆盖原范围，不能因为有只读值就恢复编辑。
it('门店、选岗与整稿依次采用本次返回的可填写项', async () => {
  const stores = [
    {
      company: '甲',
      value: '0001',
      label: '甲店',
      allowed: ['company', 'store', 'start', 'amount'],
    },
  ];
  const editor = useIssue({ ...props, directory: { stores } }, vi.fn());
  await editor.read();
  editor.change(terms);
  expect(editor.allowed.value).toContain('amount');
  entry.ListEntryPosts.mockResolvedValue({
    items: [],
    editable: ['company', 'store', 'start', 'name'],
  });
  editor.change({ start: '2027-01-01' });
  await vi.waitFor(() => expect(editor.allowed.value).toContain('name'));
  expect(editor.allowed.value).not.toContain('amount');
  entry.CreateEntryPageDraft.mockResolvedValue({
    target,
    content: { terms, name: '已读姓名' },
    editable: ['company', 'store'],
  });
  await editor.save(true);
  expect(editor.allowed.value).toEqual(['company', 'store']);
  expect(editor.values.value.name).toBe('已读姓名');
});
