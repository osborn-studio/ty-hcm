// 仅本次会话的角色管理拒绝响应有权清除当前角色配置。
import { expect, it } from 'vitest';

import { currentDenial, remainingAccess } from '../role-access';

// 保留同一菜单组下不相关的功能，父菜单改为指向工作台。
it('撤权即清除角色配置入口和旧授权，保留工作台和其他授权', () => {
  const home = { path: '/hcm/home' };
  const menus = [
    {
      children: [home, { path: '/hcm/roles' }],
      path: '/hcm',
      redirect: '/hcm/roles',
    },
  ];
  const next = remainingAccess(
    ['hcm:role:read', 'hcm:role:manage', 'hcm:other:read'],
    menus,
  );
  expect(next.codes).toEqual(['hcm:other:read']);
  expect(next.menus).toEqual([
    { children: [home], path: '/hcm', redirect: '/hcm/home' },
  ]);
  expect(menus[0]?.children).toHaveLength(2);
});

// 部分租户只包含单独的管理菜单，清除后不留空分组。
it('同时剔除顶层和分组下已失权的页面', () => {
  const restricted = { path: '/hcm/roles' };
  const tools = { path: '/tools' };
  const next = remainingAccess(
    [],
    [restricted, { children: [restricted], path: '/hcm' }, tools],
  );
  expect(next.menus).toEqual([tools]);
});

// 旧会话返回的拒绝不能修改当前登录的权限。
it('只处理当前用户资料对应的 403，忽略旧请求、未登录及单项消失', () => {
  const owner = { id: 1 };
  expect(currentDenial(403, owner, owner)).toBe(true);
  expect(currentDenial(403, owner, { id: 1 })).toBe(false);
  expect(currentDenial(403, null, null)).toBe(false);
  expect(currentDenial(401, owner, owner)).toBe(false);
  expect(currentDenial(404, owner, owner)).toBe(false);
});

// 平台管理范围丢失时两个相邻页面均应收权，保留非管理能力。
it('同时移除账号和角色管理能力，保留其他业务功能码及入口', () => {
  const next = remainingAccess(
    [
      'hcm:account:read',
      'hcm:account:manage',
      'hcm:role:read',
      'hcm:role:manage',
      'hcm:employee:read',
    ],
    [
      {
        path: '/hcm',
        redirect: '/hcm/accounts',
        children: [
          { path: '/hcm/accounts' },
          { path: '/hcm/home' },
          { path: '/hcm/roles' },
        ],
      },
    ],
  );
  expect(next.codes).toEqual(['hcm:employee:read']);
  expect(next.menus).toEqual([
    { path: '/hcm', redirect: '/hcm/home', children: [{ path: '/hcm/home' }] },
  ]);
});
