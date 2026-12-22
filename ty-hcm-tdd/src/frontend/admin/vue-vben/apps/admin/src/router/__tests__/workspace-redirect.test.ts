// 旧收藏必须在当前菜单中核对，原版菜单完全保留。
import { describe, expect, it } from 'vitest';

import { workspaceRedirect } from '../workspace-redirect';

describe('旧入口迁移', () => {
  const mode = [
    'hcm:directory:workspace',
    'directory:user:read',
    'directory:role:read',
  ];
  const active = [
    '/app/opm/user/list',
    '/app/permission/role',
    '/app/workbench',
  ];
  it('用户、角色、工作台只进入新获权入口，不转发原操作参数', () => {
    expect(workspaceRedirect('/hcm/accounts', mode, active)).toBe(active[0]);
    expect(workspaceRedirect('/hcm/roles', mode, active)).toBe(active[1]);
    expect(workspaceRedirect('/hcm/home', mode, active)).toBe(active[2]);
  });
  it('失去菜单或动作任一项时退回工作台', () => {
    expect(workspaceRedirect('/hcm/accounts', mode, ['/app/workbench'])).toBe(
      active[2],
    );
    expect(
      workspaceRedirect('/hcm/roles', ['hcm:directory:workspace'], active),
    ).toBe(active[2]);
  });
  it('未进入整合模式和普通地址不改变路由', () => {
    expect(workspaceRedirect('/hcm/accounts', [], active)).toBeUndefined();
    expect(
      workspaceRedirect('/app/opm/user/list', mode, active),
    ).toBeUndefined();
  });
});
