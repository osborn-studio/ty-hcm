// 仅复用当前登录的候选历史，不允许将中断后的单一候选自动提交。
import { expect, it, vi } from 'vitest';

import { ChoiceHistory } from '../../../../store/book-selection';
import { BookEpoch } from '../../../../stores/book-epoch';
import { BookSession } from '../book-session';

const first = { id: '1', name: '甲' };
const last = { id: '2', name: '乙' };

// 接口按顺序返回本轮候选，观察是否出现未经确认的选择。
function setup() {
  const api = {
    list: vi.fn().mockResolvedValue({ items: [first, last] }),
    open: vi.fn(),
    select: vi.fn().mockResolvedValue({}),
  };
  return { api, session: new BookSession(api, () => true) };
}

// 读取成功为空与失败均需明确提示，恢复后只能主动确认。
it.each(['empty', 'failed'])(
  '待选阶段出现 %s 后只余乙不自动选择',
  async (kind) => {
    const { api, session } = setup();
    await session.load();
    if (kind === 'empty') api.list.mockResolvedValueOnce({ items: [] });
    else api.list.mockRejectedValueOnce(new Error('候选读取失败'));
    await session.load();
    expect(session.state.mode).toBe('limited');
    expect(session.issue).toBe(kind === 'empty' ? '' : 'loadFailure');
    // 候选恢复不代表本次登录已同意选择。
    api.list.mockResolvedValue({ items: [last] });
    await session.load();
    expect(api.select).not.toHaveBeenCalled();
    expect(session.state.mode).toBe('select');
    await session.select(last.id);
    expect(api.select).toHaveBeenCalledTimes(1);
    expect(api.select).toHaveBeenCalledWith(last.id);
  },
);

// 持续保存的是本轮选择事实，刷新与不同视图不能重置。
it.each([undefined, false, true])(
  '待选失联后仅乙，重选标志 %s 仍须手选',
  async (mustReselect) => {
    const { api } = setup();
    const history = new ChoiceHistory(`test-${String(mustReselect)}`);
    history.start();
    const original = new BookSession(api, () => true, history);
    await original.load();
    api.list.mockRejectedValueOnce(new Error('无法读取'));
    await original.load();
    // 另一个实例模拟重载后从持久化信息恢复。
    const restored = new BookSession(
      api,
      () => true,
      new ChoiceHistory(history.key),
    );
    api.list.mockResolvedValue({ items: [last], mustReselect });
    await restored.load();
    expect(restored.state.mode).toBe('select');
    expect(api.select).not.toHaveBeenCalled();
    history.clear();
  },
);

// 原选择消失必须由服务明确指示。旧选和未确认的新选择均不能进入。
it.each([
  {},
  { mustReselect: false },
  { selectedId: '1' },
  { selectedId: '2' },
  { selectedId: '2', mustReselect: true },
])('已选甲撤销后拒绝矛盾响应 %j', async (reply) => {
  const { api, session } = setup();
  api.list.mockResolvedValueOnce({
    items: [first, last],
    selectedId: first.id,
  });
  await session.load();
  api.list.mockResolvedValueOnce({ items: [last], ...reply });
  await session.load();
  expect(session.issue).toBe('conflict');
  expect(session.state.mode).toBe('limited');
  expect(session.items).toEqual([]);
  // 在服务回复一致后才允许手选。
  api.list.mockResolvedValueOnce({ items: [last], mustReselect: true });
  await session.load();
  expect(session.state.mode).toBe('select');
  expect(api.select).not.toHaveBeenCalled();
});

// 待选中断由同一次登录共享，续期不清除，成功选账后绑定新的选择。
it('同源另一页重载仍待选，续期不恢复自动选择，明确选后才采纳', () => {
  const epoch = new BookEpoch('reselect-test');
  epoch.login();
  epoch.history().interrupt();
  // 续期不解除中断。
  epoch.rotate();
  const peer = new BookEpoch(epoch.key);
  expect(peer.history().decide(['2'], '', false, false)).toBe('manual');
  epoch.begin();
  epoch.finish('2');
  // 已确认的新版本只接受同一选择，退出后丢失的历史不能用于直达。
  const current = epoch.history();
  expect(current.decide(['2'], '2', false, false)).toBe('active');
  epoch.logout();
  expect(current.decide(['2'], '', false, false)).toBe('conflict');
});
// 异常选中值在申请恢复前不能被采纳，只有明确的新选择可重建登录。
it('待选撤空后长期无候选，不得采纳未经确认的乙账', async () => {
  const { session, api } = setup();
  await session.load();
  api.list.mockResolvedValue({ items: [] });
  await session.load();
  await session.load();
  expect(session.state.mode).toBe('limited');
  api.list.mockResolvedValue({ items: [last], selectedId: '2' });
  await session.load();
  expect(session.issue).toBe('conflict');
  expect(session.items).toEqual([]);
  expect(api.select).not.toHaveBeenCalled();
});

// 明确拒选后刷新、普通重读不得隐式同意。
it('拒选后只余乙，重读仍需确认', async () => {
  const { session, api } = setup();
  await session.load();
  api.select.mockRejectedValueOnce({ code: 403 });
  api.list.mockResolvedValue({ items: [last] });
  await session.select('1');
  await session.load();
  expect(session.state.mode).toBe('select');
  expect(api.select).toHaveBeenCalledTimes(1);
});

// 只撤甲的某项资格，甲仍有效时按新目录展示。
it('甲仍有效不切走，首登已选乙不重复提交', async () => {
  const { session, api } = setup();
  api.list.mockResolvedValueOnce({ items: [first, last], selectedId: '1' });
  await session.load();
  api.list.mockResolvedValueOnce({ items: [first], selectedId: '1' });
  await session.load();
  expect(session.state.bookId).toBe('1');
  const single = new BookSession(api, () => true);
  api.list.mockResolvedValueOnce({ items: [last], selectedId: '2' });
  await single.load();
  expect(single.state.bookId).toBe('2');
  expect(api.select).not.toHaveBeenCalled();
});

// 期限内仍有效的乙若已经在另一窗口明确选择，应只核实不重发。
it('确认证据缺失或损坏时限制进入，恢复后按同轮新选择进入', async () => {
  const { api } = setup();
  const history = new ChoiceHistory('missing-test');
  const view = new BookSession(api, () => true, history);
  api.list.mockResolvedValue({ items: [last] });
  await view.load();
  expect(view.issue).toBe('conflict');
  // 损坏的存储也不能作为第一次选账。
  localStorage.setItem(history.key, '{}');
  await view.load();
  expect(view.items).toEqual([]);
  history.start('2');
  api.list.mockResolvedValue({ items: [last], selectedId: '2' });
  await view.load();
  expect(view.state.bookId).toBe('2');
  expect(api.select).not.toHaveBeenCalled();
  history.clear();
});
