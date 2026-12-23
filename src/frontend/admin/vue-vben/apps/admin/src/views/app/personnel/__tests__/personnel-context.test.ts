// 路由只检查服务端已下发的成对入口，不允许从工作台补造。
import { expect, it } from 'vitest';

import { loadGrantedRoutes } from '../../../../router/access-policy';
import { hasRosterRoutes } from '../roster-access';

// 仅模拟路由响应，不能作为后端入口证明。
const list = {
  path: '/app/personnel',
  component: '/app/personnel/index',
  meta: { title: '花名册' },
};
const detail = {
  path: '/app/personnel/detail/:ref',
  component: '/app/personnel/detail/index',
  meta: { hideInMenu: true },
};

// 菜单缺失时无任何正向回退。
it('工作台、待选、单路由、未隐藏详情均不足以开放名册', async () => {
  const home = { path: '/app/workbench' };
  for (const children of [
    [home],
    [list],
    [detail],
    [list, { ...detail, meta: {} }],
  ]) {
    const routes = await loadGrantedRoutes(async () => ({
      items: [{ path: '/app', children }],
    }));
    expect(hasRosterRoutes(routes)).toBe(false);
    expect(routes[0]?.children).toEqual(
      children.filter((item) => item.path === home.path),
    );
  }
  await expect(
    loadGrantedRoutes(async () => {
      throw new Error('failed');
    }),
  ).rejects.toThrow('failed');
});

// 有效样本不改路由来源。重复入口和待选都不能通过。
it('只保留已下发且明确隐藏详情的唯一一对', async () => {
  const root = { path: '/app', children: [list, detail] };
  const read = (value: unknown) =>
    loadGrantedRoutes(async () => ({ items: [value] }));
  expect(await read(root)).toEqual([root]);
  expect(hasRosterRoutes(await read(root))).toBe(true);
  expect(hasRosterRoutes(await read({ ...root, redirect: '/app/books' }))).toBe(
    false,
  );
  expect(
    hasRosterRoutes(await read({ ...root, children: [list, list, detail] })),
  ).toBe(false);
});

// 随机引用短期保留原快照，浏览器后退也必须回收。
it('只可解析当前窗口引用，返回一次后清理并保留筛选与位置', async () => {
  const { openRosterRow, resolveTarget, backToRoster, takeReturn } =
    await import('../roster-context');
  const query = {
    day: '2026-12-23',
    snapshot: 'S',
    staffNo: '0007',
    page: 2,
    size: 20,
  };
  const state = { query, key: 'row', scroll: 245 };
  let moved = '';
  const ref = openRosterRow(state, {
    valid: () => true,
    until: Date.now() + 60_000,
    go: (path) => {
      moved = path;
    },
  });
  expect(moved).toBe(`/app/personnel/detail/${ref}`);
  expect(ref).toMatch(/^[\da-f-]{36}$/);
  expect(resolveTarget('copied')).toBeUndefined();
  expect(resolveTarget(ref)).toEqual({ query, key: 'row' });
  backToRoster();
  expect(moved).toBe('/app/personnel');
  expect(takeReturn()).toEqual(state);
  expect(resolveTarget(ref)).toBeUndefined();
  expect(takeReturn()).toBeUndefined();
});

// 账套失效或到期清除整份引用。
it('切账和到期后不得回放详情或恢复原筛选', async () => {
  const { openRosterRow, resolveTarget, takeReturn } = await import(
    '../roster-context'
  );
  const query = { day: '2026-12-23', snapshot: 'S' };
  let visible = true;
  const session = {
    valid: () => visible,
    until: Date.now() + 10_000,
    go: () => undefined,
  };
  const ref = openRosterRow({ query, key: 'A', scroll: 0 }, session);
  visible = false;
  expect(resolveTarget(ref)).toBeUndefined();
  visible = true;
  expect(takeReturn()).toBeUndefined();
  expect(() =>
    openRosterRow({ query, key: 'B', scroll: 0 }, { ...session, until: 0 }),
  ).toThrow();
});

// 不能给无关路由挂接人员组件。
it('拒绝隐藏详情指向其他组件和路径别名', async () => {
  const bad = { ...detail, component: '/app/workbench/index' };
  const alias = { ...list, path: '/unexpected' };
  const routes = await loadGrantedRoutes(async () => ({
    items: [list, bad, alias],
  }));
  expect(routes).toEqual([]);
});
