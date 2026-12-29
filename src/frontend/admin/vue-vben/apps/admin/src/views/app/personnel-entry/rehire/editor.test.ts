// 发起组件使用真实草稿、核对和发单路径，服务层仅返回合成资料。
import { expect, it, vi } from 'vitest';

import { useIssue } from '../use-issue';

const api = vi.hoisted(() => ({
  CheckEntryLogin: vi.fn(),
  IssuePersonnelEntry: vi.fn(),
  CreateEntryPageDraft: vi.fn(),
  ReadEntryPageDraft: vi.fn(),
  ListEntryPosts: vi.fn(),
}));
vi.mock('#/api', () => ({
  usePersonnel: () => ({ entry: api }),
  personnelPaging: (paging: object) => paging,
  personnelCommand: (send: unknown) => send,
}));
vi.mock('ant-design-vue', () => ({ notification: { success: vi.fn() } }));
vi.mock('../presentation', () => ({ label: (key: string) => key }));
vi.mock('../intake/labels', () => ({
  t: (key: string, data?: { day: string }) => data?.day ?? key,
}));

// 发单时保留原工作依据，手机等旧资料不写入表单。
const former = {
  employmentNo: '000009',
  profile: { name: '合成甲', phone: '10000000001' },
  history: {},
  reenter: [],
};
const directory = { allowed: ['company', 'store', 'name', 'login'] };

// 模拟原账号和保存回执。
async function setup() {
  const form = useIssue({ directory, former, edit: false, row: {} }, vi.fn());
  await form.read();
  form.change({ company: '合成公司', store: '0003', login: 'employee' });
  api.CheckEntryLogin.mockResolvedValue({
    state: 'DISABLED',
    binding: 'REUSE',
  });
  return form;
}
// 核验绑定字段。
it('停用原账号核清后恢复，核对、保存和发单都绑定同一份原档', async () => {
  const form = await setup();
  expect(await form.checkLogin()).toBe(true);
  expect(api.CheckEntryLogin).toHaveBeenCalledWith(
    expect.objectContaining({ rehireEmploymentNo: '000009' }),
  );
  savedDraft();
  await form.save(true);
  const saved = api.CreateEntryPageDraft.mock.calls[0]?.[0].content;
  expect(saved).toMatchObject({ rehireEmploymentNo: '000009', name: '合成甲' });
  expect(saved).not.toHaveProperty('phone');
  api.IssuePersonnelEntry.mockResolvedValue({});
  await form.save(false);
  expect(api.IssuePersonnelEntry).toHaveBeenCalledWith(
    expect.objectContaining({
      rehireEmploymentNo: '000009',
      registration: '007',
    }),
  );
});

// 模拟登录完成后的草稿回执。
function savedDraft() {
  api.CreateEntryPageDraft.mockResolvedValue({
    registration: '007',
    target: { sourceKey: '007' },
    content: { rehireEmploymentNo: '000009' },
    editable: directory.allowed,
  });
}

// 最早入职日取登录核对的公司日历，允许当天入职。
it('原档未展示离职日时仍按核实结果校验最早入职日期', async () => {
  const form = await setup();
  api.ListEntryPosts.mockResolvedValue({
    editable: [...directory.allowed, 'start'],
  });
  api.CheckEntryLogin.mockResolvedValue({
    state: 'NONE',
    binding: 'CREATE',
    eligibleFrom: '2027-01-01',
  });
  form.change({ start: '2026-12-31' });
  expect(await form.checkLogin()).toBe(false);
  expect(form.notice.value?.message).toBe('2027-01-01');
  form.change({ start: '2027-01-01' });
  expect(await form.checkLogin()).toBe(true);
  expect(form.login.value).toBe('create');
  expect(form.notice.value).toBeUndefined();
});

// 花名册定位消费后，列表只带草稿定位，原工作必须从服务器重新读取。
const draftTarget = {
  sourceKey: '0007',
  expectedVersion: '0002',
  objectId: '0003',
  revisionId: '0008',
  revisionNo: '02',
  origin: 'MANUAL',
  sourceVersion: undefined,
  clearNote: undefined,
  confirm: undefined,
  data: undefined,
  requestId: undefined,
  updateMask: undefined,
};

// 只通过读稿接口回填上次核实的原工作。
const terms = { company: '合成公司', store: '0003' };
const identity = {
  login: 'example',
  name: '合成甲',
  rehireEmploymentNo: '0009',
};
async function reopen() {
  const row = { draftTarget };
  const form = useIssue({ directory, edit: false, row }, vi.fn());
  api.ReadEntryPageDraft.mockResolvedValue({
    registration: '007',
    content: { terms, ...identity },
    editable: directory.allowed,
  });
  await form.read();
  return form;
}

// 返聘预查不分配或借用登记号，发单才传入本稿登记。
it('从入职列表重开返聘稿仍是重新入职，按原工作核对后沿用本稿登记', async () => {
  const form = await reopen();
  expect(form.rehire.value).toBe(true);
  api.CheckEntryLogin.mockResolvedValue({
    state: 'EXISTING',
    binding: 'REUSE',
  });
  expect(await form.checkLogin()).toBe(true);
  expect(api.CheckEntryLogin).toHaveBeenLastCalledWith({
    ...terms,
    ...identity,
  });
  api.IssuePersonnelEntry.mockResolvedValue({});
  await form.save(false);
  expect(api.IssuePersonnelEntry).toHaveBeenLastCalledWith(
    expect.objectContaining({
      ...identity,
      registration: '007',
      draft: draftTarget,
    }),
  );
});
