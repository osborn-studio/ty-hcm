// 合成响应只用于验证页面控制器，正向菜单另行联验。
import { afterEach, expect, it, vi } from 'vitest';

import { createRoster } from '../use-roster';

// 使用独立时钟验证截止端点。
afterEach(() => vi.useRealTimers());
const query = { day: '2026-12-23', page: 1, size: 20 };
const reply = {
  items: [{ key: 'A', staffNo: '0007', status: 'BLOCKED' }],
  people: 1,
  employments: 2,
  segments: 3,
  total: 2,
  snapshot: 'S',
};

// 仅状态变化可触发权限清理，不能重用旧数据。
function setup() {
  const until = new Date(Date.now() + 60_000).toISOString();
  const scope = { allowed: true, clear: vi.fn() };
  const caps = vi
    .fn()
    .mockResolvedValue({ items: [{ action: 'roster', objectId: 'A', until }] });
  const list = vi.fn().mockResolvedValue(reply);
  const model = createRoster(
    { PersonnelCapabilities: caps, PersonnelRoster: list },
    () => scope.allowed,
    scope.clear,
  );
  return { model, list, caps, scope };
}

// 没有服务端菜单时不读取任何人员接口。
it('无菜单不发请求，有菜单无能力不发列表', async () => {
  const { model, list, caps, scope } = setup();
  scope.allowed = false;
  await model.search(query);
  expect(caps).not.toHaveBeenCalled();
  scope.allowed = true;
  caps.mockResolvedValue({ items: [] });
  await model.search(query);
  expect(list).not.toHaveBeenCalled();
  expect(model.state.status).toBe('denied');
});

// 行数、人数、雇佣和段数按响应独立呈现。
it('仅显示服务返回的范围，空名册保留，范围外和不存在一致', async () => {
  const { model, list, scope } = setup();
  await model.search(query);
  expect(model.state.data).toEqual(reply);
  for (const staffNo of ['0008', '9999']) {
    list.mockResolvedValueOnce({ total: 0, items: [], snapshot: 'empty' });
    await model.search({ ...query, staffNo });
    expect(model.state.status).toBe('empty');
    expect(model.state.data?.total).toBe(0);
  }
  expect(scope.clear).not.toHaveBeenCalled();
  model.dispose();
});

// 最后发起的请求拥有唯一回填资格。
it('先发后到的旧响应和切账失效响应不得恢复', async () => {
  const { model, list, scope } = setup();
  let finish: (value: unknown) => void = () => undefined;
  list.mockReturnValueOnce(
    new Promise((resolve) => {
      finish = resolve;
    }),
  );
  const older = model.search(query);
  await vi.waitFor(() => expect(list).toHaveBeenCalledOnce());
  await model.search({ ...query, staffNo: '0007' });
  finish({ total: 55 });
  await older;
  expect(model.state.data?.total).toBe(2);
  scope.allowed = false;
  await model.search(query);
  expect(model.state.data).toBeUndefined();
  expect(model.state.query).toBeUndefined();
});

// 失败优先清掉上一页数据。
it.each([
  [409, 'conflict'],
  [403, 'denied'],
  [429, 'busy'],
  [503, 'error'],
  [0, 'network'],
] as const)('错误 %i 清旧数据并分类', async (code, status) => {
  const { model, list } = setup();
  await model.search(query);
  list.mockRejectedValueOnce(code ? { code } : new Error('network'));
  await model.search(query);
  expect(model.state.status).toBe(status);
  expect(model.state.data).toBeUndefined();
  model.dispose();
});

// 过期时先清空，另一个授权仍有效时重新按首页读取。
it('到期重新核权并更新可见范围，撤权时收起入口', async () => {
  vi.useFakeTimers();
  const { model, list, caps, scope } = setup();
  await model.search(query);
  const until = new Date(Date.now() + 120_000).toISOString();
  caps.mockResolvedValueOnce({
    items: [{ action: 'roster', objectId: 'B', until }],
  });
  list.mockResolvedValueOnce({ items: [], total: 0, snapshot: 'new' });
  await vi.advanceTimersByTimeAsync(60_000);
  expect(model.state.status).toBe('empty');
  expect(model.state.data?.total).toBe(0);
  caps.mockRejectedValueOnce({ code: 403 });
  await vi.advanceTimersByTimeAsync(60_000);
  expect(model.state.data).toBeUndefined();
  expect(scope.clear).toHaveBeenCalledOnce();
});

// 甲组字段损坏不能靠乙组的有效期维持旧内容。
it('异常授权清空后重核一次，迟到响应不得回填，仅保留乙', async () => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date('2026-12-23T09:59:00+08:00'));
  const { model, caps, list } = setup();
  const b = {
    action: 'roster',
    objectId: 'B',
    until: '2026-12-23T18:00:00+08:00',
  };
  const a = {
    action: 'roster',
    objectId: 'A',
    until: '2026-12-23T10:00:00+08:00',
  };
  caps.mockResolvedValueOnce({ items: [a, b] });
  await model.search(query);
  expect(model.state.until).toBe(Date.parse(a.until));
  // 故障和正常到期分开。第一次响应缺少甲的对象字段，第二次回读才可恢复。
  caps.mockResolvedValueOnce({
    items: [{ action: 'roster', until: a.until }, b],
  });
  caps.mockResolvedValueOnce({ items: [b] });
  list.mockResolvedValueOnce({ ...reply, items: [{ key: 'B' }], people: 1 });
  const pending = model.search(query);
  expect(model.state.data).toBeUndefined();
  await pending;
  expect(caps).toHaveBeenCalledTimes(3);
  expect(list).toHaveBeenCalledTimes(2);
  expect(model.state.data?.items?.[0]?.key).toBe('B');
  model.dispose();
});

// 复核仍不完整，进入拒绝状态，不无限重试。
it('多组授权持续缺项时关闭人员读取并废弃详情引用', async () => {
  const { openRosterRow, resolveTarget } = await import('../roster-context');
  const { model, caps, list, scope } = setup();
  const b = { action: 'roster', objectId: 'B', until: '2099-01-01T18:00:00Z' };
  const ref = openRosterRow(
    { query: { ...query, snapshot: 'private' }, key: 'K', scroll: 0 },
    { valid: () => true, until: Date.now() + 10_000, go: vi.fn() },
  );
  caps.mockResolvedValue({ items: [{ action: 'roster', objectId: 'A' }, b] });
  await model.search(query);
  expect(caps).toHaveBeenCalledTimes(2);
  expect(list).not.toHaveBeenCalled();
  expect(resolveTarget(ref)).toBeUndefined();
  expect(scope.clear).toHaveBeenCalledOnce();
  expect(model.state.status).toBe('denied');
});

// 完整与异常两次读到不同结果时，旧请求即使最后才到也不能回填。
it('甲乙授权异常补读期间，旧请求不可恢复行、计数或快照', async () => {
  const { model, caps, list } = setup();
  const b = { action: 'roster', objectId: 'B', until: '2099-01-01T18:00:00Z' };
  let finish: (value: unknown) => void = () => undefined;
  list.mockReturnValueOnce(
    new Promise((resolve) => {
      finish = resolve;
    }),
  );
  const old = model.search(query);
  await vi.waitFor(() => expect(list).toHaveBeenCalledOnce());
  // 字段缺失时拒绝旧范围，第二次读取只有乙有权。
  caps
    .mockResolvedValueOnce({ items: [{ action: 'roster', objectId: 'A' }, b] })
    .mockResolvedValueOnce({ items: [b] });
  list.mockResolvedValueOnce({
    items: [{ key: 'B' }],
    people: 1,
    snapshot: 'B',
  });
  await model.search(query);
  finish({ items: [{ key: 'A' }], people: 2, snapshot: 'A' });
  await old;
  expect(model.state.data).toEqual({
    items: [{ key: 'B' }],
    people: 1,
    snapshot: 'B',
  });
  model.dispose();
});

// 整份有效时按日内两个边界回读，不在本地拼接范围。
it('09 时有两组，10 时仅乙，18 时收起人员入口', async () => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date('2026-12-23T09:00:00+08:00'));
  const { model, caps, list, scope } = setup();
  const a = {
    action: 'roster',
    objectId: 'A',
    until: '2026-12-23T10:00:00+08:00',
  };
  const b = { ...a, objectId: 'B', until: '2026-12-23T18:00:00+08:00' };
  caps
    .mockResolvedValueOnce({ items: [a, b] })
    .mockResolvedValueOnce({ items: [b] })
    .mockResolvedValueOnce({ items: [] });
  list.mockResolvedValueOnce({
    people: 2,
    items: [{ key: 'A' }, { key: 'B' }],
  });
  list.mockResolvedValueOnce({ people: 1, items: [{ key: 'B' }] });
  await model.search(query);
  expect(model.state.data?.people).toBe(2);
  await vi.advanceTimersByTimeAsync(3_600_000);
  expect(model.state.data).toEqual({ people: 1, items: [{ key: 'B' }] });
  await vi.advanceTimersByTimeAsync(28_800_000);
  expect(model.state.data).toBeUndefined();
  expect(scope.clear).toHaveBeenCalledOnce();
  expect(list).toHaveBeenCalledTimes(2);
});

// 普通日期解析会把二月三十日进位，该记录不能用于延长其他组。
it('不接受异常日期或类型错误的授权，重新核权失败保持关闭', async () => {
  const { model, caps, list } = setup();
  const b = { action: 'roster', objectId: 'B', until: '2099-01-01T18:00:00Z' };
  caps.mockResolvedValue({
    items: [{ ...b, objectId: 'A', until: '2099-02-30T10:00:00Z' }, b],
  });
  await model.search(query);
  expect(list).not.toHaveBeenCalled();
  expect(model.state.status).toBe('denied');
  model.dispose();
});
