// 验证授权路由只来自服务端，空结果与失败均不得放宽访问范围。
import { describe, expect, it } from 'vitest';

import {
  entryHome,
  entryTarget,
  loadGrantedRoutes,
  permissionCodes,
} from '../access-policy';

describe('服务端授权路由', () => {
  // 正常请求只保留当前可访问的页面。
  it('使用服务端返回的可用路由', async () => {
    const items = [{ name: 'Workspace', path: '/workspace' }];
    expect(await loadGrantedRoutes(async () => ({ items }))).toEqual(items);
  });

  // 没有获权入口时保持空集合。
  it('空授权不会启用本地业务菜单', async () => {
    expect(await loadGrantedRoutes(async () => ({ items: [] }))).toEqual([]);
    expect(await loadGrantedRoutes(async () => undefined)).toEqual([]);
  });

  // 不接受旧入口或失效结构。
  it('拒绝无效的菜单结构', async () => {
    expect(await loadGrantedRoutes(async () => ({ items: false }))).toEqual([]);
  });

  // 故障和无权需要明确区分。
  it('服务失败透传错误，不切换到前端模式', async () => {
    const error = new Error('授权服务暂时不可用');
    await expect(loadGrantedRoutes(() => Promise.reject(error))).rejects.toBe(
      error,
    );
  });
});

describe('功能授权来源', () => {
  // 自定义角色可以与任意功能码重名，不能按角色赋予功能。
  it('只接受显式下发的权限码', () => {
    const user = { roles: ['hcm.role.manage'], codes: ['hcm.role.list'] };
    expect(permissionCodes(user)).toEqual(['hcm.role.list']);
    expect(permissionCodes({})).toEqual([]);
  });
});

// 在职人员也可能有本人入口，只有后端明确标明的专用会话才没有普通成员资料。
it('仅接受专用根菜单下唯一的本人入口', async () => {
  const child = { name: 'MyEntry', path: '/app/my-entry' };
  const root = {
    name: 'EntryHome',
    path: '/app',
    redirect: child.path,
    children: [child],
  };
  const menu = async (row: typeof root) =>
    loadGrantedRoutes(async () => ({ items: [row] }));
  expect(entryHome(await menu(root))).toBe(child.path);
  expect(entryHome(await menu({ ...root, name: 'Workspace' }))).toBeUndefined();
  expect(
    entryHome(await menu({ ...root, children: [child, child] })),
  ).toBeUndefined();
  expect(
    entryHome(await menu({ ...root, redirect: '/app/other' })),
  ).toBeUndefined();
  expect(entryHome([])).toBeUndefined();
});

// 正式入职后专用账号会多出「我的资料」，登录方式不能因此改变。
it('专用会话可同时有两个本人入口，也可只有我的资料', async () => {
  const entry = { name: 'MyEntry', path: '/app/my-entry' };
  const profile = { name: 'MyProfile', path: '/app/my-profile' };
  const home = async (children: object[], redirect = entry.path) =>
    entryHome(
      await loadGrantedRoutes(async () => ({
        items: [{ name: 'EntryHome', path: '/app', redirect, children }],
      })),
    );
  expect(await home([entry, profile])).toBe(entry.path);
  expect(await home([profile], profile.path)).toBe(profile.path);
  // 混入其他页面、名称与地址不符或重复时都不按专用会话处理。
  expect(await home([entry, { name: 'X', path: '/app/x' }])).toBeUndefined();
  expect(
    await home([{ ...profile, path: '/app/x' }], '/app/x'),
  ).toBeUndefined();
  expect(await home([profile, profile], profile.path)).toBeUndefined();
  expect(await home([])).toBeUndefined();
});

it('专用会话只停在已下发的本人页面', () => {
  const both = ['/app/my-entry', '/app/my-profile'];
  expect(entryTarget('/app/my-profile', both)).toBe('/app/my-profile');
  expect(entryTarget('/app/personnel', both)).toBe('/app/my-entry');
  // 没有下发的本人页面回到第一个可用入口。
  expect(entryTarget('/app/my-profile', ['/app/my-entry'])).toBe(
    '/app/my-entry',
  );
  expect(entryTarget('/app/my-entry', ['/app/my-profile'])).toBe(
    '/app/my-profile',
  );
  expect(entryTarget('/app/personnel', [])).toBe('/app/my-entry');
});
