// 角色成员操作只允许使用同一个用户更新入口，接口直接使用工作台的请求契约。
import type { Row } from '../../../directory/model';

import { beforeEach, expect, it, vi } from 'vitest';

import { MemberSession } from '../member-session';

// 仅测试替换传输层，用确定顺序的回读模拟用户页与角色页独立修改。
const directory = vi.hoisted(() => ({
  listDirectory: vi.fn(),
  saveDirectory: vi.fn(),
}));
vi.mock('#/api/composables/directory', () => directory);
const scope = { actor: 3, readable: true, writable: true };
const role: Row = {
  id: 1,
  code: 'OPS',
  status: 'ON',
  memberIds: [],
  version: '41',
};
// 目标账号已有关联，保存时不得清空。
const user: Row = {
  id: 5,
  username: 'li',
  realname: '小李',
  status: 'NORMAL',
  roleIds: [2],
  version: '17',
  orgUnitIds: [8],
  positionIds: [10],
};

// 必须只在服务端返回最新关联后才算保存成功。
function reply(member: Row = user, target: Row = role) {
  directory.listDirectory.mockImplementation(async (kind: string) => ({
    items: kind === 'role' ? [target] : [member],
  }));
}
beforeEach(() => {
  vi.resetAllMocks();
  reply();
  directory.saveDirectory.mockResolvedValue({ id: 5, version: '42' });
});

// 验证原版本、唯一写入、掩码和保留的角色。
function checkAssignment() {
  expect(directory.saveDirectory).toHaveBeenCalledTimes(1);
  expect(directory.saveDirectory).toHaveBeenCalledWith('user', {
    id: 5,
    expectedVersion: '17',
    updateMask: ['roleIds'],
    requestKey: expect.any(String),
    data: { roleIds: [2, 1] },
  });
  expect(user.roleIds).toEqual([2]);
}

// 两份目录都必须回读到该账号。
function savedMember(session: MemberSession) {
  const [member] = session.users;
  if (!member) throw new Error('未能重新读取目标账号');
  return member;
}

// 角色页面执行一次用户字段更新，其他组织岗位和角色保持原状。
it('在角色页添加用户仅提交 roleIds，保存后同时回读两边', async () => {
  const session = new MemberSession(() => scope);
  await session.open(role);
  session.toggle(user);
  reply(
    { ...user, version: '42', roleIds: [2, 1] },
    { ...role, memberIds: [5] },
  );
  await session.save();
  checkAssignment();
  expect(directory.listDirectory).toHaveBeenCalledTimes(4);
  expect(session.users[0]?.version).toBe('42');
  expect(session.checked(savedMember(session))).toBe(true);
});

// 最后一个角色从账号上撤回时使用显式空集合，不能忽略该字段。
it('撤回最后一个角色时明确提交空集合', async () => {
  const member = { ...user, roleIds: [1] };
  reply(member, { ...role, memberIds: [5] });
  const session = new MemberSession(() => scope);
  await session.open(role);
  session.toggle(member);
  reply({ ...user, roleIds: [], version: '42' });
  await session.save();
  expect(directory.saveDirectory.mock.calls[0]?.[1].data).toEqual({
    roleIds: [],
  });
  expect(session.checked(savedMember(session))).toBe(false);
});

// 身份冲突、保护状态与缺失版本均不能创建变更指令。
it('受保护、本人、停用和版本缺失的账号不允许被分配', async () => {
  const session = new MemberSession(() => scope);
  for (const patch of [
    { id: 3 },
    { protected: true },
    { status: 'DISABLED' },
    { version: '' },
  ]) {
    // 每种状态独立加载真实结构的候选。
    const member = { ...user, ...patch };
    reply(member);
    await session.open(role);
    session.toggle(member);
    await session.save();
  }
  expect(directory.saveDirectory).not.toHaveBeenCalled();
});

// 角色与用户读取期间并发变更时不能合成一份错误的快照。
it('两处成员列表不一致时停止操作提示重新加载', async () => {
  reply(user, { ...role, memberIds: [5] });
  const session = new MemberSession(() => scope);
  await session.open(role);
  session.toggle(user);
  await session.save();
  expect(session.issue).toBe('conflict');
  expect(directory.saveDirectory).not.toHaveBeenCalled();
});

// 旧版本拒绝后不重放，不把原快照覆盖到新用户。
it('冲突保留原请求版本并停止提交直到手工重读', async () => {
  const session = new MemberSession(() => scope);
  await session.open(role);
  session.toggle(user);
  directory.saveDirectory.mockRejectedValueOnce({ code: 409 });
  await session.save();
  await session.save();
  expect(session.issue).toBe('conflict');
  expect(directory.saveDirectory).toHaveBeenCalledTimes(1);
  await session.open(role);
  expect(session.pending).toBeUndefined();
});

// 服务器已受理但网络失败时，重试沿用请求号。
it('重复提交合并，网络重试复用同一个原始请求', async () => {
  const session = new MemberSession(() => scope);
  await session.open(role);
  session.toggle(user);
  directory.saveDirectory.mockRejectedValueOnce(new Error('offline'));
  await Promise.all([session.save(), session.save()]);
  expect(directory.saveDirectory).toHaveBeenCalledTimes(1);
  expect(session.issue).toBe('retry');
  // 即使界面重试也不能生成新的请求标识。
  reply(
    { ...user, roleIds: [1, 2], version: '42' },
    { ...role, memberIds: [5] },
  );
  await session.save();
  expect(directory.saveDirectory.mock.calls[1]).toEqual(
    directory.saveDirectory.mock.calls[0],
  );
});

// 权限失效不能留下用户、数量或允许重放的指令。
it('撤权后清空用户与角色快照，拒绝重放', async () => {
  const session = new MemberSession(() => scope);
  await session.open(role);
  session.toggle(user);
  directory.saveDirectory.mockRejectedValueOnce({ code: 403 });
  await session.save();
  expect(session.issue).toBe('denied');
  expect(session.users).toEqual([]);
  expect(session.role).toBeUndefined();
  expect(session.pending).toBeUndefined();
});

// 切换页面时旧的候选请求不能重新填充抽屉。
it('关闭后迟到的响应不回填', async () => {
  const session = new MemberSession(() => scope);
  const reading = session.open(role);
  session.reset();
  await reading;
  expect(session.users).toHaveLength(0);
  expect(session.role).toBeUndefined();
});

// 打开抽屉后会话身份变化，原凭据持有人的编辑不能跨账号提交。
it('经办人变化后不能提交上一个账号的待办', async () => {
  let actor = 3;
  const session = new MemberSession(() => ({ ...scope, actor }));
  await session.open(role);
  session.toggle(user);
  actor = 4;
  await session.save();
  expect(directory.saveDirectory).not.toHaveBeenCalled();
  expect(session.issue).toBe('denied');
  expect(session.users).toEqual([]);
});
