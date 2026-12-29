// 发起组件使用真实草稿、核对和发单路径，服务层仅返回合成资料。
import { expect, it, vi } from 'vitest';

import { useIssue } from '../use-issue';

const api = vi.hoisted(() => ({
  CheckEntryLogin: vi.fn(),
  IssuePersonnelEntry: vi.fn(),
  CreateEntryPageDraft: vi.fn(),
}));
vi.mock('#/api', () => ({
  usePersonnel: () => ({ entry: api }),
  personnelCommand: (send: unknown) => send,
}));
vi.mock('ant-design-vue', () => ({ notification: { success: vi.fn() } }));
vi.mock('../presentation', () => ({ label: (key: string) => key }));
vi.mock('../intake/labels', () => ({ t: (key: string) => key }));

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
