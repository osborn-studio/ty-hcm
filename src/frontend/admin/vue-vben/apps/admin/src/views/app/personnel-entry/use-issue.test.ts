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
vi.mock('../../../api', () => ({
  usePersonnel: () => ({ entry }),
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
  expect(editor.values.value).toMatchObject({ ...terms, name: '小乔', login: 'example', amount: '135.60' });
});

// 空项不阻拦保存，冲突先展示差异，不重投。
it('保留草稿直至明确选择，再使用新版定位保存', async () => {
  const editor = useIssue(props, vi.fn());
  editor.change({ company: '甲', name: '小乔' });
  editor.change({ store: '0001' });
  entry.CreateEntryPageDraft.mockResolvedValue({ target, content: { name: '小乔', terms } });
  await editor.save(true);
  expect(entry.CreateEntryPageDraft).toHaveBeenCalledTimes(1);
  editor.change({ name: '小桥' });
  entry.SaveEntryPageDraft.mockRejectedValueOnce({ code: 409 });
  const latest = { ...target, expectedVersion: '0008' };
  entry.ReadEntryPageDraft.mockResolvedValue({ target: latest, content: { name: '小荞', terms } });
  await editor.save(true);
  expect(editor.values.value.name).toBe('小桥');
  expect(editor.comparison.value).toContainEqual({ label: 'name', before: '小荞', after: '小桥' });
  expect(entry.SaveEntryPageDraft).toHaveBeenCalledTimes(1);
  editor.resolve(true);
  entry.SaveEntryPageDraft.mockResolvedValue({ target: latest, content: { name: '小桥', terms } });
  await editor.save(true);
  expect(entry.SaveEntryPageDraft).toHaveBeenLastCalledWith(
    expect.objectContaining({ target: latest, content: expect.objectContaining({ name: '小桥' }) }),
  );
});
