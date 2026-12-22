// 账套候选、原始核准组合和会话隔离必须由当前响应驱动。
import { describe, expect, it, vi } from 'vitest';

import { BookSession } from '../book-session';

// 核准期限使用相对时间，避免测试绑定到实际的开通记录。
const option = { id: '9007199254740999', name: '甲', admin: true };
const next = { id: '2', name: '乙', admin: false };
const approval = {
  approvalId: 'approved-a',
  orgId: 5,
  // 使用同一组合构造不同提交。
  orgName: '原有机构',
  adminId: 6,
  adminName: '管理员',
  from: new Date(Date.now() - 60_000).toISOString(),
  until: new Date(Date.now() + 600_000).toISOString(),
  purpose: 'BRAND',
  includeChildren: true,
  business: 'GENERAL',
};
const form = { code: 'A_01', name: ' 东方 ', approvalId: approval.approvalId };

// 单独构造每个会话，原始范围与业务权限不随新账套复制。
function sample(enabled = () => true) {
  const api = {
    list: vi.fn().mockResolvedValue({
      items: [option, next],
      selectedId: option.id,
      openings: [approval],
    }),
    select: vi.fn().mockResolvedValue({}),
    open: vi.fn().mockResolvedValue(next),
    adopt: vi.fn(),
  };
  return { api, session: new BookSession(api, enabled) };
}

describe('从服务器选择账套', () => {
  // 已进入业务后若服务端收回当前账套，页面需要清空旧的业务入口。
  it('只在服务端确认原选择失效后失效旧权限', async () => {
    const { api, session } = sample();
    expect(session.expired).toBe(false);
    await session.load();
    expect(session.expired).toBe(false);
    api.list.mockResolvedValueOnce({ items: [next], mustReselect: true });
    await session.load();
    expect(session.expired).toBe(true);
    session.reset();
    expect(session.expired).toBe(false);
  });
  // 非选账模式不应发起请求。
  it('旧版不查询、不能选择或开账', async () => {
    const { api, session } = sample(() => false);
    await session.load();
    await session.select('2');
    expect(session.prepare(form)).toBe(false);
    expect(api.list).not.toHaveBeenCalled();
    expect(api.select).not.toHaveBeenCalled();
  });

  // 无候选、待选和当前有效账套必须分开。
  it('过滤无效候选并保留字符串精度，撤权后不能因仅剩一项而直达', async () => {
    const { api, session } = sample();
    await session.load();
    expect(session.state).toEqual({ mode: 'ready', bookId: option.id });
    api.list.mockResolvedValue({
      items: [next, next, { id: '0' }],
      mustReselect: true,
    });
    // 刚失效的选择不能由前端恢复。
    await session.load();
    expect(session.items).toEqual([next]);
    expect(session.state.mode).toBe('select');
    await session.select(option.id);
    expect(api.select).not.toHaveBeenCalled();
    api.list.mockResolvedValue({});
    await session.load();
    expect(session.state.mode).toBe('limited');
  });

  // 后端尚未给出选中编号时，只有明确的唯一候选才可直达。
  it('首次唯一候选自动选中，多候选需要用户选择', async () => {
    const { api, session } = sample();
    api.list.mockResolvedValue({ items: [option, next] });
    await session.load();
    expect(session.state.mode).toBe('select');
    expect(api.select).not.toHaveBeenCalled();
    api.list.mockResolvedValue({ items: [option] });
    await session.load();
    expect(api.select).toHaveBeenCalledWith(option.id);
    expect(api.adopt).toHaveBeenCalledTimes(1);
  });

  // 切换重入期间不受双击影响，离开后旧令牌不再覆盖新会话。
  it('并发选择只受理一次，迟到响应不得重建登录态', async () => {
    const { api, session } = sample();
    await session.load();
    const pending = session.select(next.id);
    const repeated = session.select(next.id);
    session.reset();
    await Promise.all([pending, repeated]);
    expect(api.select).toHaveBeenCalledTimes(1);
    expect(api.adopt).not.toHaveBeenCalled();
    expect(session.items).toEqual([]);
  });

  // 切换时撤权，列表重读后允许重新选择。
  it('选择被拒后强制重选，不自动改选其他账套', async () => {
    const { api, session } = sample();
    await session.load();
    api.select.mockRejectedValueOnce({ code: 403 });
    api.list.mockResolvedValue({ items: [option] });
    await session.select(next.id);
    expect(api.list).toHaveBeenCalledTimes(2);
    expect(session.state.mode).toBe('select');
    expect(api.adopt).not.toHaveBeenCalled();
  });

  // 清空旧候选并且区分加载失败。
  it('加载失败、撤权或离开都不保留已读候选', async () => {
    const { api, session } = sample();
    await session.load();
    api.list.mockRejectedValueOnce(new Error('offline'));
    await session.load();
    expect(session.items).toEqual([]);
    expect(session.issue).toBe('loadFailure');
    const reading = session.load();
    session.reset();
    await reading;
    expect(session.items).toEqual([]);
  });
});

describe('核准后开账', () => {
  // 核对页允许返回、取消；取消后旧确认按钮不能继续开账。
  it('取消确认不提交，不修改现有选择', async () => {
    const { api, session } = sample();
    await session.load();
    session.prepare(form);
    session.cancel();
    await session.confirm();
    expect(api.open).not.toHaveBeenCalled();
    expect(session.review).toBeUndefined();
    expect(session.state.bookId).toBe(option.id);
  });

  // OpenBook 只负责开户，不能将当前会话自动切到新账套。
  it('开账后沿用原选中值，切换只由主动选择触发', async () => {
    const { api, session } = sample();
    await session.load();
    session.prepare(form);
    await session.confirm();
    expect(session.state.bookId).toBe(option.id);
    expect(api.select).not.toHaveBeenCalled();
  });

  // 大小写折叠不能把 Unicode 字符当成 ASCII 编码。
  it('账套编码只接受 ASCII 字符', async () => {
    const { session } = sample();
    await session.load();
    expect(session.prepare({ ...form, code: 'K01' })).toBe(false);
  });

  // 开账回读尚未完成就离开页面，不把回执写入新视图。
  it('开账后的回读失效后也必须清除原回执', async () => {
    const { api, session } = sample();
    await session.load();
    session.prepare(form);
    api.list.mockImplementationOnce(async () => {
      session.reset();
      return {};
    });
    await session.confirm();
    expect(session.created).toBeUndefined();
  });

  // 不接受未核准的管理员及组织输入。
  it('拒绝无效编码、空名称、控制字符和未知审批编号', async () => {
    const { api, session } = sample();
    await session.load();
    // 逐一覆盖输入边界。
    for (const bad of [
      { code: '-abc' },
      { code: 'a'.repeat(65) },
      { name: '  ' },
      { name: 'A\u0000B' },
      { name: '东'.repeat(121) },
      { approvalId: 'other' },
    ]) {
      expect(session.prepare({ ...form, ...bad })).toBe(false);
    }
    await session.confirm();
    expect(api.open).not.toHaveBeenCalled();
  });

  // 提交必须保留后端批准的对象和有效期，失败重试不能导致二次开户。
  it('二次确认才开账，网络重试保留原请求，之后重新读取候选', async () => {
    const { api, session } = sample();
    await session.load();
    expect(session.prepare(form)).toBe(true);
    expect(api.open).not.toHaveBeenCalled();
    api.open.mockRejectedValueOnce(new Error('offline'));
    await session.confirm();
    expect(session.issue).toBe('openFailure');
    // 重试与首次发送的操作号和核准数据完全相同。
    await session.confirm();
    expect(api.open.mock.calls[1]).toEqual(api.open.mock.calls[0]);
    expect(api.open.mock.calls[0]?.[0]).toEqual(expectedRequest());
    expect(session.review).toBeUndefined();
    expect(api.list).toHaveBeenCalledTimes(2);
    expect(api.adopt).not.toHaveBeenCalled();
  });

  // 避免仅凭名称或过期资料新建账套。
  it('无首管或核准已过期等同无可开账组合', async () => {
    const { api, session } = sample();
    api.list.mockResolvedValue({
      items: [option],
      selectedId: option.id,
      openings: [
        { ...approval, adminId: 0 },
        { ...approval, until: '2022-01-01T00:00:00Z' },
      ],
    });
    // 不展示已失效的核准组合。
    await session.load();
    expect(session.openings).toHaveLength(0);
    expect(session.prepare(form)).toBe(false);
  });
});

// 只使用批准数据及客户填写的编号与名称。
function expectedRequest() {
  return {
    adminId: approval.adminId,
    orgId: approval.orgId,
    from: approval.from,
    until: approval.until,
    approvalId: approval.approvalId,
    code: form.code,
    name: '东方',
    requestKey: expect.any(String),
  };
}
