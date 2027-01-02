// 以真实日名册的授权投影检查筛选、翻页和行内操作。
import { expect, it } from 'vitest';

import {
  dailyColumns,
  dailyPage,
  dailyRequest,
  entryTarget,
  rowActions,
  screenValue,
} from '../roster-daily';

// 模拟同时带有上一份名单信息的表单。
const originalForm = {
  day: '2026-12-28',
  search: ' 0007 ',
  store: '03',
  page: 9,
  snapshot: 'old',
};

// 翻页继承原条件，重新搜索丢弃旧页码与快照。
it('按一个日期和完整工号查询，改条件从首页开始', () => {
  const first = dailyRequest(originalForm, 'ACTIVE', { page: 1, size: 20 });
  expect(first).toEqual({
    day: originalForm.day,
    search: '0007',
    tab: 'ACTIVE',
    filters: { store: '03' },
    page: 1,
    size: 20,
  });
  const next = dailyRequest(
    originalForm,
    'ACTIVE',
    { page: 2, size: 20 },
    'same',
  );
  expect(next).toEqual({ ...first, page: 2, snapshot: 'same' });
  const pending = dailyRequest({}, 'PENDING', { page: 1, size: 20 });
  expect(pending).not.toHaveProperty('day');
});

// 服务端可回送新首页或拒绝原快照，两者都禁止悄悄替换原页。
it('名单更新时拒绝混用新旧结果', () => {
  expect(() => dailyPage({ reset: true, snapshot: 'new' }, 'old')).toThrow();
  expect(() => dailyPage({ snapshot: 'new' }, 'old')).toThrow();
  expect(dailyPage({ snapshot: 'old', total: 0 }, 'old')).toEqual({
    items: [],
    total: 0,
  });
});

// 列与列设置共用本次响应，字段无权时连标题也不生成。
it('离职原因只来自获权字段，名称缺少不回退到编号', () => {
  const row = {
    fields: { staffNo: '0007', company: '01', lastDay: '2026-11-30' },
  };
  expect(dailyColumns('EXITED', [row])).toEqual([
    'staffNo',
    'company',
    'lastDay',
  ]);
  expect(screenValue(row, 'company', '未设置')).toBe('未设置');
  expect(
    screenValue({ ...row, names: { company: '示例公司' } }, 'company', ''),
  ).toBe('示例公司');
  const fields = { ...row.fields, exitReason: '个人原因' };
  expect(dailyColumns('EXITED', [{ fields }])).toContain('exitReason');
  expect(dailyColumns('ACTIVE', [{ fields }])).not.toContain('exitReason');
});

// 混排时也按每行实际情况跳转，禁止携带姓名和证件。
it('待入职跳入职单，已离职只给获权人重新入职', () => {
  const row = {
    key: 'row',
    progress: 'APPROVING',
    caseId: '0012',
    actions: ['VIEW_ENTRY'],
    fields: { name: '示例' },
  };
  expect(rowActions(row, 'ALL', true)).toEqual(['view']);
  expect(entryTarget(row, 'view')).toEqual({
    path: '/app/personnel/entry',
    query: { caseId: '0012' },
  });
  expect(rowActions({}, 'EXITED', false)).toEqual(['detail']);
  expect(rowActions({}, 'EXITED', true)).toEqual(['detail', 'rehire']);
  expect(rowActions({ reentering: true }, 'EXITED', true)).toEqual(['detail']);
});

// 后端返回的进度不直接显示在页面上。
it('审批、改期和结果待核分别显示，缺少办理依据不展示入口', async () => {
  const { progressKey, visibleActions } = await import('../roster-daily');
  expect(progressKey('APPROVING')).toBe('PENDING');
  expect(progressKey('STAFF_CHECK')).toBe('staffCheck');
  expect(progressKey('RESCHEDULE_BLOCKED')).toBe('rescheduleBlocked');
  expect(progressKey('RESULT_UNKNOWN')).toBe('CHECKING');
  expect(visibleActions({ progress: 'APPROVING' }, 'PENDING')).toEqual([]);
  expect(visibleActions({ key: 'k', actions: ['DETAIL'] }, 'EXITED')).toEqual([
    'detail',
  ]);
  expect(
    visibleActions({ key: 'k', actions: ['DETAIL', 'REHIRE'] }, 'EXITED'),
  ).toContain('rehire');
});

// 分组菜单只装载新版，不把旧版月度名单带进来。
it('新版名册必须挂在员工关系分组下', async () => {
  const { isDailyMenu } = await import('../roster-access');
  const row = { path: '/app/personnel' };
  expect(isDailyMenu([{ path: '/app/relations', children: [row] }])).toBe(true);
  expect(isDailyMenu([row])).toBe(false);
});

// 先发后到的接口不能恢复已撤下的字段。
it('切换页签、撤权和关闭时丢弃在途响应', async () => {
  const { dailySession } = await import('../roster-daily');
  const session = dailySession();
  const old = session.start();
  const fresh = session.start();
  expect(old()).toBe(false);
  expect(fresh()).toBe(true);
  session.clear();
  expect(fresh()).toBe(false);
});

// 并发代理即使最后收到旧页也只能得到最新结果。
it('旧翻页晚到不会把新结果清空或恢复之前的员工', async () => {
  const { latestList } = await import('../roster-daily');
  const load = latestList<string>();
  let finish!: (value: string) => void;
  const old = load(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  expect(await load(async () => '新公司')).toBe('新公司');
  finish('旧公司');
  expect(await old).toBe('新公司');
});

// 列表中的单号与可办动作都是顶层字段，有定位无动作不授予入口。
it('只对本行明确下发的操作开放入口', async () => {
  const { visibleActions } = await import('../roster-daily');
  expect(visibleActions({ key: 'k' }, 'ACTIVE')).toEqual([]);
  expect(visibleActions({ key: 'k', actions: ['REHIRE'] }, 'ALL')).toEqual([
    'rehire',
  ]);
  expect(
    visibleActions({ caseId: '0012', actions: ['VIEW_ENTRY'] }, 'ALL'),
  ).toEqual(['view']);
  expect(visibleActions({ actions: ['VIEW_ENTRY'] }, 'PENDING')).toEqual([]);
});

// 未授权筛选不造选项，选项值保留前零，仅展示本地化名称。
it('映射服务端日期和筛选，跨页锁定实际查询日', async () => {
  const { dailyOptions, dayQuery } = await import('../roster-daily');
  const reply = {
    day: '2026-12-28',
    snapshot: 's',
    filters: { store: { options: { '001': '示例店' } } },
  };
  expect(dailyOptions(reply, '未设置')).toEqual({
    store: [{ value: '001', label: '示例店' }],
  });
  expect(dayQuery({ tab: 'ACTIVE' }, reply)).toEqual({
    day: '2026-12-28',
    snapshot: 's',
    tab: 'ACTIVE',
  });
});

// 在账套切换之外，发放的授权自身到期也必须立即清空。
it('首项授权到期清场，销毁后不再触发回调', async () => {
  const { rosterExpiry } = await import('../roster-daily');
  const { vi } = await import('vitest');
  vi.useFakeTimers();
  const clear = vi.fn();
  const schedule = rosterExpiry(clear);
  schedule.arm([
    { until: new Date(Date.now() + 2000).toISOString() },
    { until: new Date(Date.now() + 1000).toISOString() },
  ]);
  vi.advanceTimersByTime(999);
  expect(clear).not.toHaveBeenCalled();
  vi.advanceTimersByTime(1);
  expect(clear).toHaveBeenCalledOnce();
  schedule.arm([{ until: new Date(Date.now() + 1000).toISOString() }]);
  schedule.stop();
  vi.advanceTimersByTime(1000);
  expect(clear).toHaveBeenCalledOnce();
  vi.useRealTimers();
});

// 空映射经协议序列化后会消失，请求正文必须与协议一致。
it('首次和重置查询省略空筛选，保留有效门店', () => {
  const paging = { page: 1, size: 20 };
  expect(dailyRequest({}, 'ACTIVE', paging)).toStrictEqual({
    tab: 'ACTIVE',
    ...paging,
  });
  expect(
    dailyRequest({ company: '', store: undefined }, 'ACTIVE', paging),
  ).not.toHaveProperty('filters');
  expect(dailyRequest({ store: '03' }, 'ACTIVE', paging).filters).toEqual({
    store: '03',
  });
});

// 只有查看权的店长没有任何办理能力，服务端对能力查询返回拒绝，名册本身仍可看。
it('没有办理权时名册照常显示，只是没有办理按钮', async () => {
  const { rosterCapabilities } = await import('../roster-daily');
  const denied = async () => {
    throw Object.assign(new Error('PER_FORBIDDEN'), { code: 403 });
  };
  expect(await rosterCapabilities(denied)).toEqual({});
  const items = [{ action: 'entry', until: '2099-01-01T00:00:00Z' }];
  const rosterEntries = [{ until: '2099-01-01T00:00:00Z' }];
  // 可看范围一并带回，只能查看的人到点也要收起。
  const reply = { items, rosterEntries };
  expect(await rosterCapabilities(async () => reply)).toEqual(reply);
});

// 登录失效、冲突和服务故障仍要让整页停下，不能当成没有按钮。
it.each([401, 409, 503])('能力查询返回 %s 时不显示名册', async (code) => {
  const { rosterCapabilities } = await import('../roster-daily');
  const broken = async () => {
    throw Object.assign(new Error('PER'), { code });
  };
  await expect(rosterCapabilities(broken)).rejects.toMatchObject({ code });
});
